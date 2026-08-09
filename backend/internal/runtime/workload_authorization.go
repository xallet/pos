package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

var allowedWorkloadGrantActions = map[string]bool{
	"start": true,
	"stop":  true,
	"logs":  true,
	"exec":  true,
}

func (c *ControlPlane) UpsertPocketGrant(input PocketGrantInput) (PocketGrant, error) {
	return c.UpsertWorkloadGrant(input)
}

func (c *ControlPlane) ListPocketGrants() ([]PocketGrant, error) {
	return c.ListWorkloadGrants()
}

func (c *ControlPlane) AuthorizePocketAction(
	workload Manifest,
	placement WorkloadPlacement,
	action string,
	grantID string,
	approvalID string,
) (PocketApproval, bool, error) {
	return c.AuthorizeWorkloadAction(workload, placement, action, grantID, approvalID)
}

func (c *ControlPlane) ListPocketApprovals() ([]PocketApproval, error) {
	return c.ListWorkloadApprovals()
}

func (c *ControlPlane) DecidePocketApproval(id string, approve bool) (PocketApproval, error) {
	return c.DecideWorkloadApproval(id, approve)
}

func (c *ControlPlane) UpsertWorkloadGrant(input WorkloadGrantInput) (WorkloadGrant, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return WorkloadGrant{}, err
	}
	input.Name = strings.TrimSpace(input.Name)
	input.ServiceID = strings.TrimSpace(input.ServiceID)
	input.LoadID = strings.TrimSpace(input.LoadID)
	input.PocketID = strings.TrimSpace(input.PocketID)
	input.TargetNodeID = strings.TrimSpace(input.TargetNodeID)
	if input.Name == "" || (input.ServiceID == "" && input.LoadID == "" && input.PocketID == "") {
		return WorkloadGrant{}, errors.New("name and serviceId, loadId, or pocketId are required")
	}
	if input.Approval == "" {
		input.Approval = ApprovalEveryTime
	}
	if input.Approval != ApprovalAutomatic && input.Approval != ApprovalEveryTime {
		return WorkloadGrant{}, errors.New("approval must be automatic or every-time")
	}
	actions := uniqueSortedStrings(input.Actions)
	if len(actions) == 0 {
		return WorkloadGrant{}, errors.New("at least one workload action is required")
	}
	for _, action := range actions {
		if !allowedWorkloadGrantActions[action] {
			return WorkloadGrant{}, errors.New("workload grant actions must contain only start, stop, logs, or exec")
		}
	}
	if input.TargetNodeID != "" {
		node, ok := c.store.GetNode(input.TargetNodeID)
		if !ok {
			return WorkloadGrant{}, ErrNodeNotFound
		}
		if node.EntityID != entity.ID || !nodeHasRole(node, NodeRoleHost) {
			return WorkloadGrant{}, errors.New("workload grant target must be a host node in the entity")
		}
	}
	if input.ID == "" {
		input.ID = routingID("wgrant")
	}
	now := c.now()
	var created string
	if err := c.db.QueryRow(`SELECT created_at FROM workload_grants WHERE id=?`, input.ID).Scan(&created); errors.Is(err, sql.ErrNoRows) {
		created = timeText(now)
	} else if err != nil {
		return WorkloadGrant{}, err
	}
	value := WorkloadGrant{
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
	err = c.applyWorkloadGrant(value)
	if err != nil {
		return WorkloadGrant{}, err
	}
	c.audit(entity.ID, "WORKLOAD_GRANT_UPDATED", value.ID, map[string]any{
		"serviceId": value.ServiceID,
		"loadId":    value.LoadID,
		"pocketId":  value.PocketID,
		"actions":   value.Actions,
	})
	c.recordReplicationValue("WORKLOAD_GRANT_UPDATED", value.ID, entity.ID, value)
	return value, nil
}

func (c *ControlPlane) applyWorkloadGrant(value WorkloadGrant) error {
	_, err := c.db.Exec(
		`INSERT INTO workload_grants(id,entity_id,name,service_id,load_id,pocket_id,target_node_id,actions,approval,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,service_id=excluded.service_id,load_id=excluded.load_id,pocket_id=excluded.pocket_id,target_node_id=excluded.target_node_id,actions=excluded.actions,approval=excluded.approval,enabled=excluded.enabled,updated_at=excluded.updated_at`,
		value.ID, value.EntityID, value.Name, value.ServiceID, value.LoadID, value.PocketID, value.TargetNodeID,
		jsonText(value.Actions), value.Approval, boolInt(value.Enabled),
		timeText(value.CreatedAt), timeText(value.UpdatedAt),
	)
	return err
}

func (c *ControlPlane) GetWorkloadGrant(id string) (WorkloadGrant, error) {
	var value WorkloadGrant
	var actions, created, updated string
	var enabled int
	err := c.db.QueryRow(
		`SELECT id,entity_id,name,service_id,load_id,pocket_id,target_node_id,actions,approval,enabled,created_at,updated_at FROM workload_grants WHERE id=?`,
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

func (c *ControlPlane) ListWorkloadGrants() ([]WorkloadGrant, error) {
	rows, err := c.db.Query(`SELECT id FROM workload_grants ORDER BY created_at,id`)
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
	values := []WorkloadGrant{}
	for _, id := range ids {
		value, err := c.GetWorkloadGrant(id)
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

func (c *ControlPlane) AuthorizeWorkloadAction(
	workload Manifest,
	placement WorkloadPlacement,
	action string,
	grantID string,
	approvalID string,
) (WorkloadApproval, bool, error) {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return WorkloadApproval{}, false, err
	}
	if placement.TargetNodeID == identity.NodeID {
		return WorkloadApproval{}, true, nil
	}
	if approvalID != "" {
		value, err := c.GetWorkloadApproval(approvalID)
		if err != nil {
			return WorkloadApproval{}, false, err
		}
		if err := validateWorkloadApproval(value, workload, placement, action); err != nil {
			return WorkloadApproval{}, false, err
		}
		return value, value.Status == WorkloadApprovalApproved, nil
	}
	if grantID == "" {
		return WorkloadApproval{}, false, errors.New("off-device workload action requires grantId")
	}
	grant, err := c.GetWorkloadGrant(grantID)
	if err != nil {
		return WorkloadApproval{}, false, err
	}
	if !grant.Enabled || grant.EntityID != placement.EntityID ||
		(grant.ServiceID != "" && grant.ServiceID != workload.ServiceID) ||
		(grant.LoadID != "" && grant.LoadID != placement.LoadID) ||
		(grant.PocketID != "" && grant.PocketID != placement.PocketID) ||
		(grant.TargetNodeID != "" && grant.TargetNodeID != placement.TargetNodeID) ||
		!workloadGrantContainsAction(grant.Actions, action) {
		return WorkloadApproval{}, false, errors.New("workload grant does not authorize this action and placement")
	}
	if existing, err := c.findWorkloadApproval(grant.ID, workload.ID, placement.Revision, action); err == nil {
		return existing, existing.Status == WorkloadApprovalApproved, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return WorkloadApproval{}, false, err
	}
	now := c.now()
	status := WorkloadApprovalPending
	approvedBy := ""
	if grant.Approval == ApprovalAutomatic {
		status = WorkloadApprovalApproved
		approvedBy = identity.NodeID
	}
	value := WorkloadApproval{
		ID:                routingID("wapproval"),
		EntityID:          placement.EntityID,
		GrantID:           grant.ID,
		WorkloadID:        workload.ID,
		LoadID:            placement.LoadID,
		PocketID:          placement.PocketID,
		ServiceID:         workload.ServiceID,
		TargetNodeID:      placement.TargetNodeID,
		PlacementRevision: placement.Revision,
		Action:            action,
		Status:            status,
		RequestedByNodeID: identity.NodeID,
		ApprovedByNodeID:  approvedBy,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := c.applyWorkloadApproval(value); err != nil {
		return WorkloadApproval{}, false, err
	}
	c.audit(value.EntityID, "WORKLOAD_APPROVAL_REQUESTED", value.ID, map[string]any{
		"workloadId": value.WorkloadID,
		"loadId":     value.LoadID,
		"pocketId":   value.PocketID,
		"action":     value.Action,
		"status":     value.Status,
	})
	c.recordReplicationValue("WORKLOAD_APPROVAL_UPDATED", value.ID, value.EntityID, value)
	return value, value.Status == WorkloadApprovalApproved, nil
}

func workloadGrantContainsAction(actions []string, target string) bool {
	for _, action := range actions {
		if action == target {
			return true
		}
	}
	return false
}

func validateWorkloadApproval(
	value WorkloadApproval,
	workload Manifest,
	placement WorkloadPlacement,
	action string,
) error {
	if value.EntityID != placement.EntityID || value.WorkloadID != workload.ID ||
		value.ServiceID != workload.ServiceID || value.TargetNodeID != placement.TargetNodeID ||
		(value.LoadID != "" && value.LoadID != placement.LoadID) ||
		(value.PocketID != "" && value.PocketID != placement.PocketID) ||
		value.PlacementRevision != placement.Revision || value.Action != action {
		return errors.New("workload approval does not match the current action and placement")
	}
	if value.Status == WorkloadApprovalRejected {
		return errors.New("workload approval was rejected")
	}
	return nil
}

func (c *ControlPlane) findWorkloadApproval(
	grantID string,
	workloadID string,
	revision int,
	action string,
) (WorkloadApproval, error) {
	var id string
	err := c.db.QueryRow(
		`SELECT id FROM workload_approvals WHERE grant_id=? AND workload_id=? AND placement_revision=? AND action=? ORDER BY created_at DESC LIMIT 1`,
		grantID, workloadID, revision, action,
	).Scan(&id)
	if err != nil {
		return WorkloadApproval{}, err
	}
	return c.GetWorkloadApproval(id)
}

func (c *ControlPlane) GetWorkloadApproval(id string) (WorkloadApproval, error) {
	var value WorkloadApproval
	var created, updated string
	err := c.db.QueryRow(
		`SELECT id,entity_id,grant_id,workload_id,load_id,pocket_id,service_id,target_node_id,placement_revision,action,status,requested_by_node_id,approved_by_node_id,created_at,updated_at FROM workload_approvals WHERE id=?`,
		id,
	).Scan(
		&value.ID, &value.EntityID, &value.GrantID, &value.WorkloadID,
		&value.LoadID, &value.PocketID, &value.ServiceID, &value.TargetNodeID, &value.PlacementRevision,
		&value.Action, &value.Status, &value.RequestedByNodeID,
		&value.ApprovedByNodeID, &created, &updated,
	)
	if err != nil {
		return value, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func (c *ControlPlane) ListWorkloadApprovals() ([]WorkloadApproval, error) {
	rows, err := c.db.Query(`SELECT id FROM workload_approvals ORDER BY created_at,id`)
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
	values := []WorkloadApproval{}
	for _, id := range ids {
		value, err := c.GetWorkloadApproval(id)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func (c *ControlPlane) DecideWorkloadApproval(id string, approve bool) (WorkloadApproval, error) {
	value, err := c.GetWorkloadApproval(id)
	if err != nil {
		return value, err
	}
	if value.Status != WorkloadApprovalPending {
		return value, errors.New("workload approval is not pending")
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
		return value, errors.New("only the entity coordinator can decide workload approvals")
	}
	if approve {
		value.Status = WorkloadApprovalApproved
		value.ApprovedByNodeID = identity.NodeID
	} else {
		value.Status = WorkloadApprovalRejected
		value.ApprovedByNodeID = identity.NodeID
	}
	value.UpdatedAt = c.now()
	if err := c.applyWorkloadApproval(value); err != nil {
		return value, err
	}
	c.audit(value.EntityID, "WORKLOAD_APPROVAL_DECIDED", value.ID, map[string]any{
		"status":   value.Status,
		"loadId":   value.LoadID,
		"pocketId": value.PocketID,
	})
	c.recordReplicationValue("WORKLOAD_APPROVAL_UPDATED", value.ID, value.EntityID, value)
	return value, nil
}

func (c *ControlPlane) applyWorkloadApproval(value WorkloadApproval) error {
	_, err := c.db.Exec(
		`INSERT INTO workload_approvals(id,entity_id,grant_id,workload_id,load_id,pocket_id,service_id,target_node_id,placement_revision,action,status,requested_by_node_id,approved_by_node_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET status=excluded.status,approved_by_node_id=excluded.approved_by_node_id,updated_at=excluded.updated_at`,
		value.ID, value.EntityID, value.GrantID, value.WorkloadID, value.LoadID, value.PocketID, value.ServiceID,
		value.TargetNodeID, value.PlacementRevision, value.Action, value.Status,
		value.RequestedByNodeID, value.ApprovedByNodeID,
		timeText(value.CreatedAt), timeText(value.UpdatedAt),
	)
	return err
}

func (s *Server) handleWorkloadGrants(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		values, err := control.ListWorkloadGrants()
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, map[string]any{"grants": values}, http.StatusOK)
	case http.MethodPost:
		var input WorkloadGrantInput
		if !decodeBody(w, r, &input) {
			return
		}
		value, err := control.UpsertWorkloadGrant(input)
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
	value, err := control.GetWorkloadApproval(parts[0])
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
