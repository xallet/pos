package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

var allowedLoadGrantActions = map[string]bool{
	"start": true,
	"stop":  true,
	"logs":  true,
	"exec":  true,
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
		if node.EntityID != entity.ID || !nodeHasRole(node, NodeRoleHost) {
			return LoadGrant{}, errors.New("load grant target must be a host node in the entity")
		}
	}
	if input.ID == "" {
		input.ID = routingID("wgrant")
	}
	now := c.now()
	var created string
	if err := c.db.QueryRow(`SELECT created_at FROM load_grants WHERE id=?`, input.ID).Scan(&created); errors.Is(err, sql.ErrNoRows) {
		created = timeText(now)
	} else if err != nil {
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
		CreatedAt:    parseTime(created),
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

func (c *ControlPlane) applyLoadGrant(value LoadGrant) error {
	_, err := c.db.Exec(
		`INSERT INTO load_grants(id,entity_id,name,service_id,load_id,pocket_id,target_node_id,actions,approval,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,service_id=excluded.service_id,load_id=excluded.load_id,pocket_id=excluded.pocket_id,target_node_id=excluded.target_node_id,actions=excluded.actions,approval=excluded.approval,enabled=excluded.enabled,updated_at=excluded.updated_at`,
		value.ID, value.EntityID, value.Name, value.ServiceID, value.LoadID, value.PocketID, value.TargetNodeID,
		jsonText(value.Actions), value.Approval, boolInt(value.Enabled),
		timeText(value.CreatedAt), timeText(value.UpdatedAt),
	)
	return err
}

func (c *ControlPlane) GetLoadGrant(id string) (LoadGrant, error) {
	var value LoadGrant
	var actions, created, updated string
	var enabled int
	err := c.db.QueryRow(
		`SELECT id,entity_id,name,service_id,load_id,pocket_id,target_node_id,actions,approval,enabled,created_at,updated_at FROM load_grants WHERE id=?`,
		id,
	).Scan(
		&value.ID, &value.EntityID, &value.Name, &value.ServiceID,
		&value.LoadID, &value.PocketID, &value.TargetNodeID, &actions, &value.Approval, &enabled, &created, &updated,
	)
	if err != nil {
		return value, err
	}
	_ = decodeJSONStringArray(actions, &value.Actions)
	value.Enabled = enabled != 0
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func (c *ControlPlane) ListLoadGrants() ([]LoadGrant, error) {
	rows, err := c.db.Query(`SELECT id FROM load_grants ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	values := []LoadGrant{}
	for _, id := range ids {
		value, err := c.GetLoadGrant(id)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func decodeJSONStringArray(value string, output *[]string) error {
	return json.Unmarshal([]byte(value), output)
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
	var id string
	err := c.db.QueryRow(
		`SELECT id FROM load_approvals WHERE grant_id=? AND load_id=? AND placement_revision=? AND action=? ORDER BY created_at DESC LIMIT 1`,
		grantID, loadID, revision, action,
	).Scan(&id)
	if err != nil {
		return LoadApproval{}, err
	}
	return c.GetLoadApproval(id)
}

func (c *ControlPlane) GetLoadApproval(id string) (LoadApproval, error) {
	var value LoadApproval
	var created, updated string
	err := c.db.QueryRow(
		`SELECT id,entity_id,grant_id,load_id,pocket_id,service_id,target_node_id,placement_revision,action,status,requested_by_node_id,approved_by_node_id,created_at,updated_at FROM load_approvals WHERE id=?`,
		id,
	).Scan(
		&value.ID, &value.EntityID, &value.GrantID, &value.LoadID,
		&value.PocketID, &value.ServiceID, &value.TargetNodeID, &value.PlacementRevision,
		&value.Action, &value.Status, &value.RequestedByNodeID,
		&value.ApprovedByNodeID, &created, &updated,
	)
	if err != nil {
		return value, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func (c *ControlPlane) ListLoadApprovals() ([]LoadApproval, error) {
	rows, err := c.db.Query(`SELECT id FROM load_approvals ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	values := []LoadApproval{}
	for _, id := range ids {
		value, err := c.GetLoadApproval(id)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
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
	_, err := c.db.Exec(
		`INSERT INTO load_approvals(id,entity_id,grant_id,load_id,pocket_id,service_id,target_node_id,placement_revision,action,status,requested_by_node_id,approved_by_node_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET status=excluded.status,approved_by_node_id=excluded.approved_by_node_id,updated_at=excluded.updated_at`,
		value.ID, value.EntityID, value.GrantID, value.LoadID, value.PocketID, value.ServiceID,
		value.TargetNodeID, value.PlacementRevision, value.Action, value.Status,
		value.RequestedByNodeID, value.ApprovedByNodeID,
		timeText(value.CreatedAt), timeText(value.UpdatedAt),
	)
	return err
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
