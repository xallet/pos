package runtime

import (
	"database/sql"
	"errors"
	"strings"

	packagekernel "github.com/xallet/xallet/kernel"
)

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
	input.TargetNodeID = strings.TrimSpace(input.TargetNodeID)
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
	var existing *LoadGrant
	if current, err := c.loadAuthorizationRepository().GetLoadGrant(input.ID); err == nil {
		existing = &current
	} else if !errors.Is(err, sql.ErrNoRows) {
		return LoadGrant{}, err
	}
	value, err := packagekernel.BuildLoadGrant(input, entity.ID, input.ID, existing, now)
	if err != nil {
		return LoadGrant{}, err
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
	}
	value, status, err := packagekernel.ChangeLoadGrantStatus(value, entity.ID, enabled, revoke, c.now())
	if err != nil {
		return LoadGrant{}, err
	}
	if err := c.applyLoadGrant(value); err != nil {
		return LoadGrant{}, err
	}
	c.audit(entity.ID, "LOAD_GRANT_STATUS_UPDATED", value.ID, map[string]any{"status": status})
	c.recordReplicationValue("LOAD_GRANT_UPDATED", value.ID, entity.ID, value)
	return value, nil
}

func (c *ControlPlane) applyLoadGrant(value LoadGrant) error {
	var existing *LoadGrant
	current, err := c.loadAuthorizationRepository().GetLoadGrant(value.ID)
	if err == nil {
		existing = &current
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	merged, persist := packagekernel.MergeLoadGrant(existing, value)
	if !persist {
		return nil
	}
	return c.loadAuthorizationRepository().PutLoadGrant(merged)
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
	request := loadActionAuthorizationRequest(load, placement, identity.NodeID, action, grantID, approvalID)
	var grant *LoadGrant
	var existingApproval *LoadApproval
	if request.ApprovalID != "" {
		value, err := c.GetLoadApproval(request.ApprovalID)
		if err != nil {
			return LoadApproval{}, false, err
		}
		existingApproval = &value
	} else if request.TargetNodeID != request.LocalNodeID && request.GrantID != "" {
		value, err := c.GetLoadGrant(request.GrantID)
		if err != nil {
			return LoadApproval{}, false, err
		}
		grant = &value
		if existing, findErr := c.findLoadApproval(value.ID, request.PlacementLoadID, request.PlacementRevision, request.Action); findErr == nil {
			existingApproval = &existing
		} else if !errors.Is(findErr, sql.ErrNoRows) {
			return LoadApproval{}, false, findErr
		}
	}
	newApprovalID := ""
	if request.TargetNodeID != request.LocalNodeID && request.ApprovalID == "" && request.GrantID != "" && existingApproval == nil {
		newApprovalID = routingID("wapproval")
	}
	plan, err := packagekernel.PlanLoadActionAuthorization(request, grant, existingApproval, newApprovalID, c.now())
	if err != nil {
		return LoadApproval{}, false, err
	}
	if !plan.PersistApproval {
		return plan.Approval, plan.Allowed, nil
	}
	value := plan.Approval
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
	return value, plan.Allowed, nil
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
	entity, err := c.GetEntity()
	if err != nil {
		return value, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return value, err
	}
	value, err = packagekernel.DecideLoadApproval(value, entity.ID, entity.CoordinatorNodeID, identity.NodeID, approve, c.now())
	if err != nil {
		return value, err
	}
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

func loadActionAuthorizationRequest(
	load Manifest,
	placement LoadPlacement,
	localNodeID string,
	action string,
	grantID string,
	approvalID string,
) packagekernel.LoadActionAuthorizationRequest {
	return packagekernel.LoadActionAuthorizationRequest{
		EntityID:          strings.TrimSpace(placement.EntityID),
		LocalNodeID:       strings.TrimSpace(localNodeID),
		LoadID:            strings.TrimSpace(load.ID),
		PlacementLoadID:   strings.TrimSpace(placement.LoadID),
		PocketID:          strings.TrimSpace(placement.PocketID),
		ServiceID:         strings.TrimSpace(load.ServiceID),
		TargetNodeID:      strings.TrimSpace(placement.TargetNodeID),
		PlacementRevision: placement.Revision,
		Action:            strings.ToLower(strings.TrimSpace(action)),
		GrantID:           strings.TrimSpace(grantID),
		ApprovalID:        strings.TrimSpace(approvalID),
	}
}
