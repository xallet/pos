package runtime

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"

	packagekernel "github.com/akive/xallet/backend/kernel"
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
	members := make([]packagekernel.LoadReplicaMemberRecord, 0, len(value.Members))
	for _, member := range value.Members {
		members = append(members, packagekernel.LoadReplicaMemberRecord{
			ParentLoadID: value.ParentLoadID,
			Ordinal:      member.Ordinal,
			LoadID:       member.LoadID,
			ServiceID:    value.ServiceID,
			UpdatedAt:    value.UpdatedAt,
		})
	}
	return c.loadReplicaRepository().ReplaceLoadReplicaMembers(value.ParentLoadID, value.ServiceID, members, value.UpdatedAt)
}

func (c *ControlPlane) GetLoadReplicaSet(parentLoadID string) (LoadReplicaSet, error) {
	records, err := c.loadReplicaRepository().ListLoadReplicaMembers(parentLoadID)
	if err != nil {
		return LoadReplicaSet{}, err
	}
	value := LoadReplicaSet{ParentLoadID: parentLoadID, Members: []LoadReplicaMember{}}
	for _, record := range records {
		placement, err := c.GetLoadPlacement(record.LoadID)
		if err != nil {
			return LoadReplicaSet{}, err
		}
		member := LoadReplicaMember{
			Ordinal: record.Ordinal, LoadID: record.LoadID, Placement: placement,
		}
		member.Placement = placement
		value.ServiceID = record.ServiceID
		value.Members = append(value.Members, member)
		value.UpdatedAt = record.UpdatedAt
	}
	if len(value.Members) == 0 {
		return LoadReplicaSet{}, sql.ErrNoRows
	}
	value.DesiredReplicas = len(value.Members)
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
