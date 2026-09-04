package runtime

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

var allowedLoadGrantActions = map[string]bool{
	"start":   true,
	"stop":    true,
	"logs":    true,
	"exec":    true,
	"handoff": true,
}

func (c *ControlPlane) UpsertPocketGrant(input PocketGrantInput) (PocketGrant, error) {
	return c.UpsertLoadGrant(input)
}

func (c *ControlPlane) ListPocketGrants() ([]PocketGrant, error) {
	return c.ListLoadGrants()
}

func (c *ControlPlane) AuthorizePocketAction(
	load Manifest,
	placement LoadPlacement,
	action string,
	grantID string,
	approvalID string,
) (PocketApproval, bool, error) {
	return c.AuthorizeLoadAction(load, placement, action, grantID, approvalID)
}

func (c *ControlPlane) ListPocketApprovals() ([]PocketApproval, error) {
	return c.ListLoadApprovals()
}

func (c *ControlPlane) DecidePocketApproval(id string, approve bool) (PocketApproval, error) {
	return c.DecideLoadApproval(id, approve)
}

func (c *ControlPlane) UpsertLoadGrant(input LoadGrantInput) (LoadGrant, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return LoadGrant{}, err
	}
	input.Name = strings.TrimSpace(input.Name)
	input.ServiceID = strings.TrimSpace(input.ServiceID)
	input.LoadID = strings.TrimSpace(input.LoadID)
	input.PocketID = strings.TrimSpace(input.PocketID)
	input.TargetNodeID = strings.TrimSpace(input.TargetNodeID)
	if input.Name == "" || (input.ServiceID == "" && input.LoadID == "" && input.PocketID == "") {
		return LoadGrant{}, errors.New("name and serviceId, loadId, or pocketId are required")
	}
	if input.Approval == "" {
		input.Approval = ApprovalEveryTime
	}
	if input.Approval != ApprovalAutomatic && input.Approval != ApprovalEveryTime {
		return LoadGrant{}, errors.New("approval must be automatic or every-time")
	}
	actions := uniqueSortedStrings(input.Actions)
	if len(actions) == 0 {
		return LoadGrant{}, errors.New("at least one load action is required")
	}
	for _, action := range actions {
		if !allowedLoadGrantActions[action] {
			return LoadGrant{}, errors.New("load grant actions must contain only start, stop, logs, or exec")
		}
	}
	if input.TargetNodeID != "" {
		node, ok := c.store.GetNode(input.TargetNodeID)
		if !ok {
			return LoadGrant{}, ErrNodeNotFound
		}
		if node.EntityID != entity.ID || !isRuntimePeer(node) {
			return LoadGrant{}, errors.New("load grant target must be a host node in the entity")
		}
	}
	if input.ID == "" {
		input.ID = routingID("wgrant")
	}
	now := c.now()
	created := now
	if existing, err := c.loadAuthorizationRepository().GetLoadGrant(input.ID); err == nil {
		if existing.EntityID != entity.ID {
			return LoadGrant{}, errors.New("permission belongs to another Entity")
		}
		if existing.RevokedAt != nil {
			return LoadGrant{}, errors.New("revoked permission cannot be changed")
		}
		created = existing.CreatedAt
	} else if !errors.Is(err, sql.ErrNoRows) {
		return LoadGrant{}, err
	}
	value := LoadGrant{
		ID:           input.ID,
		EntityID:     entity.ID,
		Name:         input.Name,
		ServiceID:    input.ServiceID,
		LoadID:       input.LoadID,
		PocketID:     input.PocketID,
		TargetNodeID: input.TargetNodeID,
		Actions:      actions,
		Approval:     input.Approval,
		Enabled:      defaultEnabled(input.Enabled),
		CreatedAt:    created,
		UpdatedAt:    now,
	}
	err = c.applyLoadGrant(value)
	if err != nil {
		return LoadGrant{}, err
	}
	c.audit(entity.ID, "LOAD_GRANT_UPDATED", value.ID, map[string]any{
		"serviceId": value.ServiceID,
		"loadId":    value.LoadID,
		"pocketId":  value.PocketID,
		"actions":   value.Actions,
	})
	c.recordReplicationValue("LOAD_GRANT_UPDATED", value.ID, entity.ID, value)
	return value, nil
}

func (c *ControlPlane) SetLoadGrantEnabled(id string, enabled bool) (LoadGrant, error) {
	return c.updateLoadGrantPermission(id, enabled, false)
}

func (c *ControlPlane) RevokeLoadGrant(id string) (LoadGrant, error) {
	return c.updateLoadGrantPermission(id, false, true)
}

func (c *ControlPlane) updateLoadGrantPermission(id string, enabled, revoke bool) (LoadGrant, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return LoadGrant{}, err
	}
	value, err := c.loadAuthorizationRepository().GetLoadGrant(strings.TrimSpace(id))
	if err != nil {
		return LoadGrant{}, err
	}
	if value.EntityID != entity.ID {
		return LoadGrant{}, errors.New("permission belongs to another Entity")
	}
	if value.RevokedAt != nil {
		if revoke {
			return value, nil
		}
		return LoadGrant{}, errors.New("revoked permission cannot be changed")
	}
	now := c.now()
	value.Enabled = enabled
	value.UpdatedAt = now
	if revoke {
		value.RevokedAt = &now
	}
	if err := c.applyLoadGrant(value); err != nil {
		return LoadGrant{}, err
	}
	status := "disabled"
	if enabled {
		status = "active"
	}
	if revoke {
		status = "revoked"
	}
	c.audit(entity.ID, "LOAD_GRANT_STATUS_UPDATED", value.ID, map[string]any{"status": status})
	c.recordReplicationValue("LOAD_GRANT_UPDATED", value.ID, entity.ID, value)
	return value, nil
}

func (c *ControlPlane) applyLoadGrant(value LoadGrant) error {
	if value.RevokedAt != nil {
		value.Enabled = false
	}
	existing, err := c.loadAuthorizationRepository().GetLoadGrant(value.ID)
	if err == nil && existing.RevokedAt != nil && value.RevokedAt == nil {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return c.loadAuthorizationRepository().PutLoadGrant(value)
}

func (c *ControlPlane) GetLoadGrant(id string) (LoadGrant, error) {
	return c.loadAuthorizationRepository().GetLoadGrant(id)
}

func (c *ControlPlane) ListLoadGrants() ([]LoadGrant, error) {
	return c.loadAuthorizationRepository().ListLoadGrants()
}

func (c *ControlPlane) AuthorizeLoadAction(
	load Manifest,
	placement LoadPlacement,
	action string,
	grantID string,
	approvalID string,
) (LoadApproval, bool, error) {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return LoadApproval{}, false, err
	}
	if placement.TargetNodeID == identity.NodeID {
		return LoadApproval{}, true, nil
	}
	if approvalID != "" {
		value, err := c.GetLoadApproval(approvalID)
		if err != nil {
			return LoadApproval{}, false, err
		}
		if err := validateLoadApproval(value, load, placement, action); err != nil {
			return LoadApproval{}, false, err
		}
		return value, value.Status == LoadApprovalApproved, nil
	}
	if grantID == "" {
		return LoadApproval{}, false, errors.New("off-device load action requires grantId")
	}
	grant, err := c.GetLoadGrant(grantID)
	if err != nil {
		return LoadApproval{}, false, err
	}
	if !grant.Enabled || grant.EntityID != placement.EntityID ||
		(grant.ServiceID != "" && grant.ServiceID != load.ServiceID) ||
		(grant.LoadID != "" && grant.LoadID != placement.LoadID) ||
		(grant.PocketID != "" && grant.PocketID != placement.PocketID) ||
		(grant.TargetNodeID != "" && grant.TargetNodeID != placement.TargetNodeID) ||
		!loadGrantContainsAction(grant.Actions, action) {
		return LoadApproval{}, false, errors.New("load grant does not authorize this action and placement")
	}
	if existing, err := c.findLoadApproval(grant.ID, load.ID, placement.Revision, action); err == nil {
		return existing, existing.Status == LoadApprovalApproved, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return LoadApproval{}, false, err
	}
	now := c.now()
	status := LoadApprovalPending
	approvedBy := ""
	if grant.Approval == ApprovalAutomatic {
		status = LoadApprovalApproved
		approvedBy = identity.NodeID
	}
	value := LoadApproval{
		ID:                routingID("wapproval"),
		EntityID:          placement.EntityID,
		GrantID:           grant.ID,
		LoadID:            placement.LoadID,
		PocketID:          placement.PocketID,
		ServiceID:         load.ServiceID,
		TargetNodeID:      placement.TargetNodeID,
		PlacementRevision: placement.Revision,
		Action:            action,
		Status:            status,
		RequestedByNodeID: identity.NodeID,
		ApprovedByNodeID:  approvedBy,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := c.applyLoadApproval(value); err != nil {
		return LoadApproval{}, false, err
	}
	c.audit(value.EntityID, "LOAD_APPROVAL_REQUESTED", value.ID, map[string]any{
		"loadId":   value.LoadID,
		"pocketId": value.PocketID,
		"action":   value.Action,
		"status":   value.Status,
	})
	c.recordReplicationValue("LOAD_APPROVAL_UPDATED", value.ID, value.EntityID, value)
	return value, value.Status == LoadApprovalApproved, nil
}

func loadGrantContainsAction(actions []string, target string) bool {
	for _, action := range actions {
		if action == target {
			return true
		}
	}
	return false
}

func validateLoadApproval(
	value LoadApproval,
	load Manifest,
	placement LoadPlacement,
	action string,
) error {
	if value.EntityID != placement.EntityID || value.LoadID != load.ID ||
		value.ServiceID != load.ServiceID || value.TargetNodeID != placement.TargetNodeID ||
		(value.LoadID != "" && value.LoadID != placement.LoadID) ||
		(value.PocketID != "" && value.PocketID != placement.PocketID) ||
		value.PlacementRevision != placement.Revision || value.Action != action {
		return errors.New("load approval does not match the current action and placement")
	}
	if value.Status == LoadApprovalRejected {
		return errors.New("load approval was rejected")
	}
	return nil
}

func (c *ControlPlane) findLoadApproval(
	grantID string,
	loadID string,
	revision int,
	action string,
) (LoadApproval, error) {
	return c.loadAuthorizationRepository().FindLoadApproval(grantID, loadID, revision, action)
}

func (c *ControlPlane) GetLoadApproval(id string) (LoadApproval, error) {
	return c.loadAuthorizationRepository().GetLoadApproval(id)
}

func (c *ControlPlane) ListLoadApprovals() ([]LoadApproval, error) {
	return c.loadAuthorizationRepository().ListLoadApprovals()
}

func (c *ControlPlane) DecideLoadApproval(id string, approve bool) (LoadApproval, error) {
	value, err := c.GetLoadApproval(id)
	if err != nil {
		return value, err
	}
	if value.Status != LoadApprovalPending {
		return value, errors.New("load approval is not pending")
	}
	entity, err := c.GetEntity()
	if err != nil {
		return value, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return value, err
	}
	if entity.CoordinatorNodeID != "" && entity.CoordinatorNodeID != identity.NodeID {
		return value, errors.New("only the entity coordinator can decide load approvals")
	}
	if approve {
		value.Status = LoadApprovalApproved
		value.ApprovedByNodeID = identity.NodeID
	} else {
		value.Status = LoadApprovalRejected
		value.ApprovedByNodeID = identity.NodeID
	}
	value.UpdatedAt = c.now()
	if err := c.applyLoadApproval(value); err != nil {
		return value, err
	}
	c.audit(value.EntityID, "LOAD_APPROVAL_DECIDED", value.ID, map[string]any{
		"status":   value.Status,
		"loadId":   value.LoadID,
		"pocketId": value.PocketID,
	})
	c.recordReplicationValue("LOAD_APPROVAL_UPDATED", value.ID, value.EntityID, value)
	return value, nil
}

func (c *ControlPlane) applyLoadApproval(value LoadApproval) error {
	return c.loadAuthorizationRepository().PutLoadApproval(value)
}

func (s *Server) handleLoadGrants(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		values, err := control.ListLoadGrants()
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, map[string]any{"grants": values}, http.StatusOK)
	case http.MethodPost:
		var input LoadGrantInput
		if !decodeBody(w, r, &input) {
			return
		}
		value, err := control.UpsertLoadGrant(input)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleScopedAuthorization(w http.ResponseWriter, r *http.Request, scope, scopeID string, parts []string) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	if scope != "load" && scope != "pocket" {
		http.NotFound(w, r)
		return
	}

	switch parts[0] {
	case "grants":
		if len(parts) != 1 {
			http.NotFound(w, r)
			return
		}
		s.handleScopedGrants(w, r, control, scope, scopeID)
	case "approvals":
		s.handleScopedApprovals(w, r, control, scope, scopeID, parts[1:])
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleScopedGrants(w http.ResponseWriter, r *http.Request, control *ControlPlane, scope, scopeID string) {
	switch r.Method {
	case http.MethodGet:
		values, err := control.ListPocketGrants()
		if err != nil {
			routingError(w, err)
			return
		}
		filtered := make([]PocketGrant, 0, len(values))
		for _, value := range values {
			if (scope == "load" && value.LoadID == scopeID) || (scope == "pocket" && value.PocketID == scopeID) {
				filtered = append(filtered, value)
			}
		}
		writeJSON(w, map[string]any{"grants": filtered}, http.StatusOK)
	case http.MethodPost:
		var input PocketGrantInput
		if !decodeBody(w, r, &input) {
			return
		}
		if scope == "load" {
			if input.LoadID != "" && input.LoadID != scopeID {
				http.Error(w, "loadId does not match route", http.StatusBadRequest)
				return
			}
			input.LoadID = scopeID
		} else {
			if input.PocketID != "" && input.PocketID != scopeID {
				http.Error(w, "pocketId does not match route", http.StatusBadRequest)
				return
			}
			input.PocketID = scopeID
		}
		value, err := control.UpsertPocketGrant(input)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleScopedApprovals(w http.ResponseWriter, r *http.Request, control *ControlPlane, scope, scopeID string, parts []string) {
	if len(parts) == 0 {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		values, err := control.ListPocketApprovals()
		if err != nil {
			routingError(w, err)
			return
		}
		filtered := make([]PocketApproval, 0, len(values))
		for _, value := range values {
			if (scope == "load" && value.LoadID == scopeID) || (scope == "pocket" && value.PocketID == scopeID) {
				filtered = append(filtered, value)
			}
		}
		writeJSON(w, map[string]any{"approvals": filtered}, http.StatusOK)
		return
	}
	if len(parts) != 2 || r.Method != http.MethodPost || (parts[1] != "approve" && parts[1] != "reject") {
		http.NotFound(w, r)
		return
	}
	value, err := control.GetLoadApproval(parts[0])
	if err != nil {
		routingError(w, err)
		return
	}
	if (scope == "load" && value.LoadID != scopeID) || (scope == "pocket" && value.PocketID != scopeID) {
		http.NotFound(w, r)
		return
	}
	value, err = control.DecidePocketApproval(parts[0], parts[1] == "approve")
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, value, http.StatusOK)
}
