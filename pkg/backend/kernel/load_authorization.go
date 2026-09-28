package kernel

import (
	"errors"
	"sort"
	"strings"
	"time"
)

var allowedLoadGrantActions = map[string]struct{}{
	"start":   {},
	"stop":    {},
	"logs":    {},
	"exec":    {},
	"handoff": {},
}

// LoadActionAuthorizationRequest is the provider-neutral identity of one
// action against a placed Worker Load. The host resolves Entity, local Node,
// and placement records before asking the kernel to evaluate grant policy.
type LoadActionAuthorizationRequest struct {
	EntityID          string
	LocalNodeID       string
	LoadID            string
	PlacementLoadID   string
	PocketID          string
	ServiceID         string
	TargetNodeID      string
	PlacementRevision int
	Action            string
	GrantID           string
	ApprovalID        string
}

// LoadActionAuthorization is the kernel decision. PersistApproval tells the
// host that the returned record is newly created and must be stored before the
// action can be dispatched.
type LoadActionAuthorization struct {
	Approval        LoadApproval
	Allowed         bool
	PersistApproval bool
}

// BuildLoadGrant validates and normalizes an Entity-scoped Load grant. Node
// membership is a host-projected trust fact and is validated by the caller
// before this pure policy function is invoked.
func BuildLoadGrant(input LoadGrantInput, entityID, id string, existing *LoadGrant, now time.Time) (LoadGrant, error) {
	input.ID = strings.TrimSpace(firstNonEmpty(input.ID, id))
	input.Name = strings.TrimSpace(input.Name)
	input.ServiceID = strings.TrimSpace(input.ServiceID)
	input.LoadID = strings.TrimSpace(input.LoadID)
	input.PocketID = strings.TrimSpace(input.PocketID)
	input.TargetNodeID = strings.TrimSpace(input.TargetNodeID)
	entityID = strings.TrimSpace(entityID)
	if entityID == "" {
		return LoadGrant{}, errors.New("load grant requires an Entity")
	}
	if input.ID == "" {
		return LoadGrant{}, errors.New("load grant id is required")
	}
	if input.Name == "" || (input.ServiceID == "" && input.LoadID == "" && input.PocketID == "") {
		return LoadGrant{}, errors.New("name and serviceId, loadId, or pocketId are required")
	}
	if input.Approval == "" {
		input.Approval = ApprovalEveryTime
	}
	if input.Approval != ApprovalAutomatic && input.Approval != ApprovalEveryTime {
		return LoadGrant{}, errors.New("approval must be automatic or every-time")
	}
	actions, err := normalizeLoadGrantActions(input.Actions)
	if err != nil {
		return LoadGrant{}, err
	}
	createdAt := now
	if existing != nil {
		if existing.EntityID != entityID {
			return LoadGrant{}, errors.New("permission belongs to another Entity")
		}
		if existing.RevokedAt != nil {
			return LoadGrant{}, errors.New("revoked permission cannot be changed")
		}
		createdAt = existing.CreatedAt
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	return LoadGrant{
		ID: input.ID, EntityID: entityID, Name: input.Name,
		ServiceID: input.ServiceID, LoadID: input.LoadID, PocketID: input.PocketID,
		TargetNodeID: input.TargetNodeID, Actions: actions, Approval: input.Approval,
		Enabled: enabled, CreatedAt: createdAt, UpdatedAt: now,
	}, nil
}

// ChangeLoadGrantStatus applies the reversible disable and terminal revoke
// lifecycle without involving a persistence implementation.
func ChangeLoadGrantStatus(value LoadGrant, entityID string, enabled, revoke bool, now time.Time) (LoadGrant, string, error) {
	if value.EntityID != strings.TrimSpace(entityID) {
		return LoadGrant{}, "", errors.New("permission belongs to another Entity")
	}
	if value.RevokedAt != nil {
		if revoke {
			return value, "revoked", nil
		}
		return LoadGrant{}, "", errors.New("revoked permission cannot be changed")
	}
	value.Enabled = enabled
	value.UpdatedAt = now
	status := "disabled"
	if enabled {
		status = "active"
	}
	if revoke {
		value.Enabled = false
		value.RevokedAt = &now
		status = "revoked"
	}
	return value, status, nil
}

// MergeLoadGrant preserves terminal revocation when an older replicated value
// arrives. The bool reports whether the incoming value should be persisted.
func MergeLoadGrant(existing *LoadGrant, incoming LoadGrant) (LoadGrant, bool) {
	if incoming.RevokedAt != nil {
		incoming.Enabled = false
	}
	if existing != nil && existing.RevokedAt != nil && incoming.RevokedAt == nil {
		return *existing, false
	}
	return incoming, true
}

// PlanLoadActionAuthorization evaluates one local or off-device action. The
// host supplies already persisted grant/approval records; the kernel returns a
// new approval record only when policy requires one.
func PlanLoadActionAuthorization(
	request LoadActionAuthorizationRequest,
	grant *LoadGrant,
	existingApproval *LoadApproval,
	newApprovalID string,
	now time.Time,
) (LoadActionAuthorization, error) {
	request = normalizeLoadActionAuthorizationRequest(request)
	if request.EntityID == "" || request.LocalNodeID == "" || request.LoadID == "" ||
		request.ServiceID == "" || request.TargetNodeID == "" || request.Action == "" {
		return LoadActionAuthorization{}, errors.New("load authorization requires Entity, local Node, Load, service, target Node, and action")
	}
	if request.TargetNodeID == request.LocalNodeID {
		return LoadActionAuthorization{Allowed: true}, nil
	}
	if request.ApprovalID != "" {
		if existingApproval == nil || existingApproval.ID != request.ApprovalID {
			return LoadActionAuthorization{}, errors.New("load approval is unavailable")
		}
		if err := ValidateLoadApproval(*existingApproval, request); err != nil {
			return LoadActionAuthorization{}, err
		}
		return LoadActionAuthorization{Approval: *existingApproval, Allowed: existingApproval.Status == LoadApprovalApproved}, nil
	}
	if request.GrantID == "" {
		return LoadActionAuthorization{}, errors.New("off-device load action requires grantId")
	}
	if grant == nil || grant.ID != request.GrantID {
		return LoadActionAuthorization{}, errors.New("load grant is unavailable")
	}
	if err := validateLoadGrantForAction(*grant, request); err != nil {
		return LoadActionAuthorization{}, err
	}
	if existingApproval != nil {
		if err := ValidateLoadApproval(*existingApproval, request); err != nil {
			return LoadActionAuthorization{}, err
		}
		return LoadActionAuthorization{Approval: *existingApproval, Allowed: existingApproval.Status == LoadApprovalApproved}, nil
	}
	newApprovalID = strings.TrimSpace(newApprovalID)
	if newApprovalID == "" {
		return LoadActionAuthorization{}, errors.New("new load approval id is required")
	}
	status := LoadApprovalPending
	approvedBy := ""
	if grant.Approval == ApprovalAutomatic {
		status = LoadApprovalApproved
		approvedBy = request.LocalNodeID
	}
	approval := LoadApproval{
		ID: newApprovalID, EntityID: request.EntityID, GrantID: grant.ID,
		LoadID: request.PlacementLoadID, PocketID: request.PocketID, ServiceID: request.ServiceID,
		TargetNodeID: request.TargetNodeID, PlacementRevision: request.PlacementRevision,
		Action: request.Action, Status: status, RequestedByNodeID: request.LocalNodeID,
		ApprovedByNodeID: approvedBy, CreatedAt: now, UpdatedAt: now,
	}
	return LoadActionAuthorization{Approval: approval, Allowed: status == LoadApprovalApproved, PersistApproval: true}, nil
}

// ValidateLoadApproval binds a durable approval to the exact current action
// and placement. A rejected decision is terminal for that approval record.
func ValidateLoadApproval(value LoadApproval, request LoadActionAuthorizationRequest) error {
	request = normalizeLoadActionAuthorizationRequest(request)
	if (request.ApprovalID != "" && value.ID != request.ApprovalID) ||
		value.EntityID != request.EntityID || value.LoadID != request.LoadID ||
		value.ServiceID != request.ServiceID || value.TargetNodeID != request.TargetNodeID ||
		(value.LoadID != "" && value.LoadID != request.PlacementLoadID) ||
		(value.PocketID != "" && value.PocketID != request.PocketID) ||
		value.PlacementRevision != request.PlacementRevision || value.Action != request.Action {
		return errors.New("load approval does not match the current action and placement")
	}
	if value.Status == LoadApprovalRejected {
		return errors.New("load approval was rejected")
	}
	return nil
}

// DecideLoadApproval applies coordinator authority and the terminal approval
// decision. Persistence, replication, and audit emission remain host adapters.
func DecideLoadApproval(value LoadApproval, entityID, coordinatorNodeID, localNodeID string, approve bool, now time.Time) (LoadApproval, error) {
	if value.Status != LoadApprovalPending {
		return value, errors.New("load approval is not pending")
	}
	if value.EntityID != strings.TrimSpace(entityID) {
		return value, errors.New("load approval belongs to another Entity")
	}
	coordinatorNodeID = strings.TrimSpace(coordinatorNodeID)
	localNodeID = strings.TrimSpace(localNodeID)
	if localNodeID == "" {
		return value, errors.New("local Node identity is required")
	}
	if coordinatorNodeID != "" && coordinatorNodeID != localNodeID {
		return value, errors.New("only the entity coordinator can decide load approvals")
	}
	if approve {
		value.Status = LoadApprovalApproved
	} else {
		value.Status = LoadApprovalRejected
	}
	value.ApprovedByNodeID = localNodeID
	value.UpdatedAt = now
	return value, nil
}

func validateLoadGrantForAction(grant LoadGrant, request LoadActionAuthorizationRequest) error {
	if !grant.Enabled || grant.RevokedAt != nil || grant.EntityID != request.EntityID ||
		(grant.ServiceID != "" && grant.ServiceID != request.ServiceID) ||
		(grant.LoadID != "" && grant.LoadID != request.PlacementLoadID) ||
		(grant.PocketID != "" && grant.PocketID != request.PocketID) ||
		(grant.TargetNodeID != "" && grant.TargetNodeID != request.TargetNodeID) ||
		!containsLoadGrantAction(grant.Actions, request.Action) {
		return errors.New("load grant does not authorize this action and placement")
	}
	return nil
}

func normalizeLoadGrantActions(values []string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	actions := make([]string, 0, len(values))
	for _, value := range values {
		action := strings.ToLower(strings.TrimSpace(value))
		if action == "" {
			continue
		}
		if _, allowed := allowedLoadGrantActions[action]; !allowed {
			return nil, errors.New("load grant actions must contain only start, stop, logs, exec, or handoff")
		}
		if _, exists := seen[action]; exists {
			continue
		}
		seen[action] = struct{}{}
		actions = append(actions, action)
	}
	if len(actions) == 0 {
		return nil, errors.New("at least one load action is required")
	}
	sort.Strings(actions)
	return actions, nil
}

func containsLoadGrantAction(actions []string, target string) bool {
	target = strings.ToLower(strings.TrimSpace(target))
	for _, action := range actions {
		if strings.ToLower(strings.TrimSpace(action)) == target {
			return true
		}
	}
	return false
}

func normalizeLoadActionAuthorizationRequest(value LoadActionAuthorizationRequest) LoadActionAuthorizationRequest {
	value.EntityID = strings.TrimSpace(value.EntityID)
	value.LocalNodeID = strings.TrimSpace(value.LocalNodeID)
	value.LoadID = strings.TrimSpace(value.LoadID)
	value.PlacementLoadID = strings.TrimSpace(firstNonEmpty(value.PlacementLoadID, value.LoadID))
	value.PocketID = strings.TrimSpace(value.PocketID)
	value.ServiceID = strings.TrimSpace(value.ServiceID)
	value.TargetNodeID = strings.TrimSpace(value.TargetNodeID)
	value.Action = strings.ToLower(strings.TrimSpace(value.Action))
	value.GrantID = strings.TrimSpace(value.GrantID)
	value.ApprovalID = strings.TrimSpace(value.ApprovalID)
	return value
}
