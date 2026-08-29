package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	packagekernel "github.com/akive/xallet/backend/kernel"
	"github.com/google/uuid"
)

const maximumCrossHostReplicas = 32

func (c *ControlPlane) ScaleLoadAcrossHosts(
	parent Manifest,
	driver *Driver,
	count int,
) (LoadReplicaSet, error) {
	return c.scaleLoadAcrossHosts(parent, driver, count, nil)
}

// ScaleLoadAcrossHostsAfterRetirement commits a scale-down after the Server
// has successfully stopped every removed member. Keeping the lifecycle step
// outside ControlPlane prevents persistence from silently forgetting a
// running remote Load.
func (c *ControlPlane) ScaleLoadAcrossHostsAfterRetirement(
	parent Manifest,
	driver *Driver,
	count int,
	retiredLoadIDs []string,
) (LoadReplicaSet, error) {
	return c.scaleLoadAcrossHosts(parent, driver, count, retiredLoadIDs)
}

func (c *ControlPlane) scaleLoadAcrossHosts(
	parent Manifest,
	driver *Driver,
	count int,
	retiredLoadIDs []string,
) (LoadReplicaSet, error) {
	if count < 1 || count > maximumCrossHostReplicas {
		return LoadReplicaSet{}, errors.New("replicas must be between 1 and 32")
	}
	existing, err := c.GetLoadReplicaSet(parent.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return LoadReplicaSet{}, err
	}
	if err == nil && count < len(existing.Members) {
		retired := make(map[string]struct{}, len(retiredLoadIDs))
		for _, loadID := range retiredLoadIDs {
			loadID = strings.TrimSpace(loadID)
			if loadID != "" {
				retired[loadID] = struct{}{}
			}
		}
		for _, member := range existing.Members[count:] {
			if _, ok := retired[member.LoadID]; !ok {
				return LoadReplicaSet{}, fmt.Errorf("replica %s must be stopped before membership removal", member.LoadID)
			}
		}
		members := append([]LoadReplicaMember(nil), existing.Members[:count]...)
		existing.Members = members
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

type LoadReplicaScaleInput struct {
	Replicas   int    `json:"replicas"`
	GrantID    string `json:"grantId,omitempty"`
	ApprovalID string `json:"approvalId,omitempty"`
}

type replicaScaleStop struct {
	member   LoadReplicaMember
	load     Manifest
	approval LoadApproval
}

// scaleLoadAcrossHosts performs the lifecycle half of a cross-host scale
// down. It returns a pending approval without changing membership, allowing a
// headless client to resume with the approval ID after the user decides.
func (s *Server) scaleLoadAcrossHosts(
	ctx context.Context,
	control *ControlPlane,
	parent Manifest,
	driver *Driver,
	input LoadReplicaScaleInput,
) (LoadReplicaSet, *LoadApproval, error) {
	if control == nil {
		return LoadReplicaSet{}, nil, errors.New("routing unavailable")
	}
	if input.Replicas < 1 || input.Replicas > maximumCrossHostReplicas {
		return LoadReplicaSet{}, nil, errors.New("replicas must be between 1 and 32")
	}
	existing, err := control.GetLoadReplicaSet(parent.ID)
	if errors.Is(err, sql.ErrNoRows) {
		value, scaleErr := control.ScaleLoadAcrossHosts(parent, driver, input.Replicas)
		return value, nil, scaleErr
	}
	if err != nil {
		return LoadReplicaSet{}, nil, err
	}
	if input.Replicas >= len(existing.Members) {
		value, scaleErr := control.ScaleLoadAcrossHosts(parent, driver, input.Replicas)
		return value, nil, scaleErr
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return LoadReplicaSet{}, nil, err
	}
	entity, err := control.GetEntity()
	if err != nil {
		return LoadReplicaSet{}, nil, err
	}
	approvalLoadID := ""
	if strings.TrimSpace(input.ApprovalID) != "" {
		approval, approvalErr := control.GetLoadApproval(input.ApprovalID)
		if approvalErr != nil {
			return LoadReplicaSet{}, nil, approvalErr
		}
		approvalLoadID = approval.LoadID
	}
	retiring := existing.Members[input.Replicas:]
	stops := make([]replicaScaleStop, 0, len(retiring))
	for _, member := range retiring {
		load, found := s.store.GetRuntimeManifest(member.LoadID)
		if !found {
			load, found = s.catalog.GetByServiceID(parent.ServiceID)
			if !found {
				return LoadReplicaSet{}, nil, fmt.Errorf("replica %s has no runtime definition", member.LoadID)
			}
			load.ID = member.LoadID
		}
		memberApprovalID := input.ApprovalID
		if approvalLoadID != "" && approvalLoadID != member.LoadID {
			// A scale-down approval is scoped to one remote Load. The grant is
			// retained for the remaining excess members so a user can approve
			// them one at a time without losing the operation's target.
			memberApprovalID = ""
		}
		approval, authorized, authorizeErr := control.AuthorizePocketAction(
			load, member.Placement, "stop", input.GrantID, memberApprovalID,
		)
		if authorizeErr != nil {
			return LoadReplicaSet{}, nil, authorizeErr
		}
		if !authorized {
			return existing, &approval, nil
		}
		stops = append(stops, replicaScaleStop{member: member, load: load, approval: approval})
	}
	retired := make([]string, 0, len(stops))
	for _, stop := range stops {
		if stop.member.Placement.TargetNodeID == identity.NodeID {
			if s.supervisor == nil {
				return LoadReplicaSet{}, nil, errors.New("local Load supervisor is unavailable")
			}
			if _, stopErr := s.supervisor.Stop(ctx, stop.load); stopErr != nil {
				return LoadReplicaSet{}, nil, fmt.Errorf("stop replica %s: %w", stop.member.LoadID, stopErr)
			}
		} else {
			if _, dispatchErr := s.dispatchRemoteLoadCommand(ctx, control, stop.member.LoadID, StatusStopped, stop.approval.ID); dispatchErr != nil {
				return LoadReplicaSet{}, nil, fmt.Errorf("stop remote replica %s: %w", stop.member.LoadID, dispatchErr)
			}
		}
		retired = append(retired, stop.member.LoadID)
		control.audit(entity.ID, "LOAD_REPLICA_RETIRED", stop.member.LoadID, map[string]any{
			"parentLoadId": parent.ID, "targetNodeId": stop.member.Placement.TargetNodeID,
		})
	}
	value, err := control.ScaleLoadAcrossHostsAfterRetirement(parent, driver, input.Replicas, retired)
	return value, nil, err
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
		var input LoadReplicaScaleInput
		if !decodeBody(w, r, &input) {
			return
		}
		driver, err := s.supervisor.driverFor(load)
		if err != nil || driver.Kind != DriverOCI {
			http.Error(w, "load does not have an OCI runtime definition", http.StatusUnprocessableEntity)
			return
		}
		value, approval, err := s.scaleLoadAcrossHosts(r.Context(), control, load, driver, input)
		if err != nil {
			routingError(w, err)
			return
		}
		if approval != nil {
			writeJSON(w, map[string]any{"replicaSet": value, "approval": approval}, http.StatusAccepted)
			return
		}
		writeJSON(w, value, http.StatusOK)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
