package runtime

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"

	"github.com/google/uuid"
)

const maximumCrossHostReplicas = 32

func (c *ControlPlane) ScaleWorkloadAcrossHosts(
	parent Manifest,
	driver *Driver,
	count int,
) (WorkloadReplicaSet, error) {
	if count < 1 || count > maximumCrossHostReplicas {
		return WorkloadReplicaSet{}, errors.New("replicas must be between 1 and 32")
	}
	existing, err := c.GetWorkloadReplicaSet(parent.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return WorkloadReplicaSet{}, err
	}
	if err == nil && count < len(existing.Members) {
		return WorkloadReplicaSet{}, errors.New("scale-down requires stopping replica workloads explicitly")
	}
	parent = singleHostReplicaManifest(parent, c.store.host)
	if _, err := c.store.RegisterRuntimeManifest(parent); err != nil {
		return WorkloadReplicaSet{}, err
	}
	members := append([]WorkloadReplicaMember(nil), existing.Members...)
	usedNodes := []string{}
	for _, member := range members {
		usedNodes = append(usedNodes, member.Placement.TargetNodeID)
	}
	if len(members) == 0 {
		placement, err := c.PlanWorkloadPlacement(
			parent, parent.Hosts[c.store.host].Driver,
			WorkloadPlacementInput{ExcludeNodeIDs: usedNodes},
		)
		if err != nil {
			return WorkloadReplicaSet{}, err
		}
		members = append(members, WorkloadReplicaMember{
			Ordinal: 0, WorkloadID: parent.ID, Placement: placement,
		})
		usedNodes = append(usedNodes, placement.TargetNodeID)
	}
	for len(members) < count {
		replica := parent
		replica.ID = uuid.NewString()
		placement, err := c.PlanWorkloadPlacement(
			replica, replica.Hosts[c.store.host].Driver,
			WorkloadPlacementInput{ExcludeNodeIDs: usedNodes},
		)
		if err != nil {
			return WorkloadReplicaSet{}, err
		}
		if _, err := c.store.RegisterRuntimeManifest(replica); err != nil {
			return WorkloadReplicaSet{}, err
		}
		member := WorkloadReplicaMember{
			Ordinal: len(members), WorkloadID: replica.ID, Placement: placement,
		}
		members = append(members, member)
		usedNodes = append(usedNodes, placement.TargetNodeID)
	}
	value := WorkloadReplicaSet{
		ParentWorkloadID: parent.ID,
		ServiceID:        parent.ServiceID,
		DesiredReplicas:  count,
		Members:          members,
		UpdatedAt:        c.now(),
	}
	if err := c.applyWorkloadReplicaSet(value); err != nil {
		return WorkloadReplicaSet{}, err
	}
	entity, err := c.GetEntity()
	if err != nil {
		return WorkloadReplicaSet{}, err
	}
	c.audit(entity.ID, "WORKLOAD_REPLICA_SET_UPDATED", parent.ID, map[string]any{
		"replicas": count,
	})
	c.recordReplicationValue("WORKLOAD_REPLICA_SET_UPDATED", parent.ID, entity.ID, value)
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

func (c *ControlPlane) applyWorkloadReplicaSet(value WorkloadReplicaSet) error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(
		`DELETE FROM workload_replica_members WHERE parent_workload_id=?`,
		value.ParentWorkloadID,
	); err != nil {
		return err
	}
	for _, member := range value.Members {
		if _, err := tx.Exec(
			`INSERT INTO workload_replica_members(parent_workload_id,ordinal,workload_id,service_id,updated_at) VALUES(?,?,?,?,?)`,
			value.ParentWorkloadID, member.Ordinal, member.WorkloadID,
			value.ServiceID, timeText(value.UpdatedAt),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c *ControlPlane) GetWorkloadReplicaSet(parentWorkloadID string) (WorkloadReplicaSet, error) {
	rows, err := c.db.Query(
		`SELECT ordinal,workload_id,service_id,updated_at FROM workload_replica_members WHERE parent_workload_id=? ORDER BY ordinal`,
		parentWorkloadID,
	)
	if err != nil {
		return WorkloadReplicaSet{}, err
	}
	type memberRow struct {
		ordinal    int
		workloadID string
		serviceID  string
		updated    string
	}
	memberRows := []memberRow{}
	var updated string
	for rows.Next() {
		var row memberRow
		if err := rows.Scan(&row.ordinal, &row.workloadID, &row.serviceID, &row.updated); err != nil {
			rows.Close()
			return WorkloadReplicaSet{}, err
		}
		memberRows = append(memberRows, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return WorkloadReplicaSet{}, err
	}
	rows.Close()
	value := WorkloadReplicaSet{ParentWorkloadID: parentWorkloadID, Members: []WorkloadReplicaMember{}}
	for _, row := range memberRows {
		placement, err := c.GetWorkloadPlacement(row.workloadID)
		if err != nil {
			return WorkloadReplicaSet{}, err
		}
		member := WorkloadReplicaMember{
			Ordinal: row.ordinal, WorkloadID: row.workloadID, Placement: placement,
		}
		member.Placement = placement
		value.ServiceID = row.serviceID
		value.Members = append(value.Members, member)
		updated = row.updated
	}
	if len(value.Members) == 0 {
		return WorkloadReplicaSet{}, sql.ErrNoRows
	}
	value.DesiredReplicas = len(value.Members)
	value.UpdatedAt = parseTime(updated)
	sort.Slice(value.Members, func(i, j int) bool {
		return value.Members[i].Ordinal < value.Members[j].Ordinal
	})
	return value, nil
}

func (s *Server) handleWorkloadReplicas(w http.ResponseWriter, r *http.Request, workload Manifest) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		value, err := control.GetWorkloadReplicaSet(workload.ID)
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
		driver, err := s.supervisor.driverFor(workload)
		if err != nil || driver.Kind != DriverOCI {
			http.Error(w, "workload does not have an OCI runtime definition", http.StatusUnprocessableEntity)
			return
		}
		value, err := control.ScaleWorkloadAcrossHosts(workload, driver, input.Replicas)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
