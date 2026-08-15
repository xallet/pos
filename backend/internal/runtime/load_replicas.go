package runtime

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"

	"github.com/google/uuid"
)

const maximumCrossHostReplicas = 32

func (c *ControlPlane) ScaleLoadAcrossHosts(
	parent Manifest,
	driver *Driver,
	count int,
) (LoadReplicaSet, error) {
	if count < 1 || count > maximumCrossHostReplicas {
		return LoadReplicaSet{}, errors.New("replicas must be between 1 and 32")
	}
	existing, err := c.GetLoadReplicaSet(parent.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return LoadReplicaSet{}, err
	}
	if err == nil && count < len(existing.Members) {
		return LoadReplicaSet{}, errors.New("scale-down requires stopping replica loads explicitly")
	}
	parent = singleHostReplicaManifest(parent, c.store.host)
	if _, err := c.store.RegisterRuntimeManifest(parent); err != nil {
		return LoadReplicaSet{}, err
	}
	members := append([]LoadReplicaMember(nil), existing.Members...)
	usedNodes := []string{}
	for _, member := range members {
		usedNodes = append(usedNodes, member.Placement.TargetNodeID)
	}
	if len(members) == 0 {
		placement, err := c.PlanLoadPlacement(
			parent, parent.Hosts[c.store.host].Driver,
			LoadPlacementInput{ExcludeNodeIDs: usedNodes},
		)
		if err != nil {
			return LoadReplicaSet{}, err
		}
		members = append(members, LoadReplicaMember{
			Ordinal: 0, LoadID: parent.ID, Placement: placement,
		})
		usedNodes = append(usedNodes, placement.TargetNodeID)
	}
	for len(members) < count {
		replica := parent
		replica.ID = uuid.NewString()
		placement, err := c.PlanLoadPlacement(
			replica, replica.Hosts[c.store.host].Driver,
			LoadPlacementInput{ExcludeNodeIDs: usedNodes},
		)
		if err != nil {
			return LoadReplicaSet{}, err
		}
		if _, err := c.store.RegisterRuntimeManifest(replica); err != nil {
			return LoadReplicaSet{}, err
		}
		member := LoadReplicaMember{
			Ordinal: len(members), LoadID: replica.ID, Placement: placement,
		}
		members = append(members, member)
		usedNodes = append(usedNodes, placement.TargetNodeID)
	}
	value := LoadReplicaSet{
		ParentLoadID:    parent.ID,
		ServiceID:       parent.ServiceID,
		DesiredReplicas: count,
		Members:         members,
		UpdatedAt:       c.now(),
	}
	if err := c.applyLoadReplicaSet(value); err != nil {
		return LoadReplicaSet{}, err
	}
	entity, err := c.GetEntity()
	if err != nil {
		return LoadReplicaSet{}, err
	}
	c.audit(entity.ID, "LOAD_REPLICA_SET_UPDATED", parent.ID, map[string]any{
		"replicas": count,
	})
	c.recordReplicationValue("LOAD_REPLICA_SET_UPDATED", parent.ID, entity.ID, value)
	return value, nil
}

func singleHostReplicaManifest(value Manifest, host HostKind) Manifest {
	target, ok := value.Hosts[host]
	if !ok || target.Driver == nil {
		return value
	}
	driver := *target.Driver
	driver.Replicas = 1
	target.Driver = &driver
	hosts := make(map[HostKind]HostTarget, len(value.Hosts))
	for key, candidate := range value.Hosts {
		hosts[key] = candidate
	}
	hosts[host] = target
	value.Hosts = hosts
	return value
}

func (c *ControlPlane) applyLoadReplicaSet(value LoadReplicaSet) error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`DELETE FROM load_replica_members WHERE parent_load_id=?`,
		value.ParentLoadID,
	); err != nil {
		return err
	}
	for _, member := range value.Members {
		if _, err := tx.Exec(
			`INSERT INTO load_replica_members(parent_load_id,ordinal,load_id,service_id,updated_at) VALUES(?,?,?,?,?)`,
			value.ParentLoadID, member.Ordinal, member.LoadID,
			value.ServiceID, timeText(value.UpdatedAt),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c *ControlPlane) GetLoadReplicaSet(parentLoadID string) (LoadReplicaSet, error) {
	rows, err := c.db.Query(
		`SELECT ordinal,load_id,service_id,updated_at FROM load_replica_members WHERE parent_load_id=? ORDER BY ordinal`,
		parentLoadID,
	)
	if err != nil {
		return LoadReplicaSet{}, err
	}
	type memberRow struct {
		ordinal   int
		loadID    string
		serviceID string
		updated   string
	}
	memberRows := []memberRow{}
	var updated string
	for rows.Next() {
		var row memberRow
		if err := rows.Scan(&row.ordinal, &row.loadID, &row.serviceID, &row.updated); err != nil {
			rows.Close()
			return LoadReplicaSet{}, err
		}
		memberRows = append(memberRows, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return LoadReplicaSet{}, err
	}
	rows.Close()
	value := LoadReplicaSet{ParentLoadID: parentLoadID, Members: []LoadReplicaMember{}}
	for _, row := range memberRows {
		placement, err := c.GetLoadPlacement(row.loadID)
		if err != nil {
			return LoadReplicaSet{}, err
		}
		member := LoadReplicaMember{
			Ordinal: row.ordinal, LoadID: row.loadID, Placement: placement,
		}
		member.Placement = placement
		value.ServiceID = row.serviceID
		value.Members = append(value.Members, member)
		updated = row.updated
	}
	if len(value.Members) == 0 {
		return LoadReplicaSet{}, sql.ErrNoRows
	}
	value.DesiredReplicas = len(value.Members)
	value.UpdatedAt = parseTime(updated)
	sort.Slice(value.Members, func(i, j int) bool {
		return value.Members[i].Ordinal < value.Members[j].Ordinal
	})
	return value, nil
}

func (s *Server) handleLoadReplicas(w http.ResponseWriter, r *http.Request, load Manifest) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		value, err := control.GetLoadReplicaSet(load.ID)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	case http.MethodPost:
		var input struct {
			Replicas int `json:"replicas"`
		}
		if !decodeBody(w, r, &input) {
			return
		}
		driver, err := s.supervisor.driverFor(load)
		if err != nil || driver.Kind != DriverOCI {
			http.Error(w, "load does not have an OCI runtime definition", http.StatusUnprocessableEntity)
			return
		}
		value, err := control.ScaleLoadAcrossHosts(load, driver, input.Replicas)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
