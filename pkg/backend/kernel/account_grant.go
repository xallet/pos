package kernel

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// BuildAccountGrant validates and normalizes one provider-account event Grant.
// The host resolves the AccountLink and existing durable record before calling
// this pure policy function.
func BuildAccountGrant(input GrantInput, entityID, id string, account AccountLink, existing *Grant, now time.Time) (Grant, error) {
	entityID = strings.TrimSpace(entityID)
	input.ID = strings.TrimSpace(firstNonEmpty(input.ID, id))
	input.Name = strings.TrimSpace(input.Name)
	input.AccountLinkID = strings.TrimSpace(input.AccountLinkID)
	if entityID == "" {
		return Grant{}, errors.New("account grant requires an Entity")
	}
	if input.ID == "" {
		return Grant{}, errors.New("account grant id is required")
	}
	eventTypes := normalizeGrantValues(input.EventTypes)
	allowedFields := normalizeGrantValues(input.AllowedFields)
	if input.Name == "" || input.AccountLinkID == "" || len(eventTypes) == 0 || len(allowedFields) == 0 {
		return Grant{}, errors.New("name, accountLinkId, eventTypes, and allowedFields are required")
	}
	if account.ID != input.AccountLinkID || account.EntityID != entityID || account.Status != AccountActive {
		return Grant{}, errors.New("active account link not found")
	}
	if input.Approval == "" {
		input.Approval = ApprovalEveryTime
	}
	if input.Approval != ApprovalAutomatic && input.Approval != ApprovalEveryTime {
		return Grant{}, errors.New("approval must be automatic or every-time")
	}
	createdAt := now
	if existing != nil {
		if existing.EntityID != entityID {
			return Grant{}, errors.New("permission belongs to another Entity")
		}
		if existing.RevokedAt != nil {
			return Grant{}, errors.New("revoked permission cannot be changed")
		}
		createdAt = existing.CreatedAt
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	return Grant{
		ID: input.ID, EntityID: entityID, Name: input.Name,
		AccountLinkID: input.AccountLinkID, EventTypes: eventTypes,
		AllowedFields: allowedFields, Approval: input.Approval, Enabled: enabled,
		CreatedAt: createdAt, UpdatedAt: now,
	}, nil
}

// ChangeAccountGrantStatus applies reversible disable and terminal revoke
// semantics without depending on a persistence implementation.
func ChangeAccountGrantStatus(value Grant, entityID string, enabled, revoke bool, now time.Time) (Grant, string, error) {
	if value.EntityID != strings.TrimSpace(entityID) {
		return Grant{}, "", errors.New("permission belongs to another Entity")
	}
	if value.RevokedAt != nil {
		if revoke {
			return value, "revoked", nil
		}
		return Grant{}, "", errors.New("revoked permission cannot be changed")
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

// MergeAccountGrant prevents replicated stale state from resurrecting a
// terminally revoked Grant. The bool reports whether the incoming value should
// be persisted.
func MergeAccountGrant(existing *Grant, incoming Grant) (Grant, bool) {
	if incoming.RevokedAt != nil {
		incoming.Enabled = false
	}
	if existing != nil && existing.RevokedAt != nil && incoming.RevokedAt == nil {
		return *existing, false
	}
	return incoming, true
}

// BuildEventRoute binds one delivery route to an active Account Grant. Target
// endpoint selection and Node trust remain later execution decisions.
func BuildEventRoute(input RouteInput, entityID, id string, grant Grant, existing *Route, now time.Time) (Route, error) {
	entityID = strings.TrimSpace(entityID)
	input.ID = strings.TrimSpace(firstNonEmpty(input.ID, id))
	input.Name = strings.TrimSpace(input.Name)
	input.AccountLinkID = strings.TrimSpace(input.AccountLinkID)
	input.EventType = strings.TrimSpace(input.EventType)
	input.GrantID = strings.TrimSpace(input.GrantID)
	input.TargetCapability = strings.TrimSpace(input.TargetCapability)
	input.PreferredNodeID = strings.TrimSpace(input.PreferredNodeID)
	if entityID == "" {
		return Route{}, errors.New("event route requires an Entity")
	}
	if input.ID == "" {
		return Route{}, errors.New("event route id is required")
	}
	if input.Name == "" || input.AccountLinkID == "" || input.GrantID == "" || input.TargetCapability == "" {
		return Route{}, errors.New("name, accountLinkId, grantId, and targetCapability are required")
	}
	if input.TargetPlacement != "" && input.TargetPlacement != NodePlacementDevice && input.TargetPlacement != NodePlacementRemote {
		return Route{}, errors.New("targetPlacement must be device or remote")
	}
	if grant.ID != input.GrantID || grant.EntityID != entityID || !grant.Enabled || grant.RevokedAt != nil {
		return Route{}, errors.New("active grant not found")
	}
	if grant.AccountLinkID != input.AccountLinkID {
		return Route{}, errors.New("route and grant must use the same account")
	}
	createdAt := now
	if existing != nil {
		if existing.EntityID != entityID {
			return Route{}, errors.New("route belongs to another Entity")
		}
		createdAt = existing.CreatedAt
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	return Route{
		ID: input.ID, EntityID: entityID, Name: input.Name,
		AccountLinkID: input.AccountLinkID, EventType: input.EventType, GrantID: input.GrantID,
		TargetCapability: input.TargetCapability, TargetPlacement: input.TargetPlacement,
		PreferredNodeID: input.PreferredNodeID, Enabled: enabled,
		CreatedAt: createdAt, UpdatedAt: now,
	}, nil
}

func normalizeGrantValues(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
