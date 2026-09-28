package kernel

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

var (
	ErrEventRoutingEntityRequired  = errors.New("event routing entity is required")
	ErrEventRoutingAccountInvalid  = errors.New("event routing account is not active")
	ErrEventRoutingContentRequired = errors.New("event routing content id is required")
)

// EventRouteCandidate joins a neutral Route with its already-authorized Grant
// record. Database joins and account lookup stay outside the kernel; this
// contract lets the kernel make the routing decision without owning storage.
type EventRouteCandidate struct {
	Route Route
	Grant Grant
}

type EventRoutingRequest struct {
	EntityID   string
	Account    AccountLink
	Event      ChannelEvent
	Candidates []EventRouteCandidate
	Now        time.Time
}

type EventDeliveryPlan struct {
	DeliveryID       string
	EntityID         string
	EventID          string
	ContentID        string
	RouteID          string
	GrantID          string
	TargetCapability string
	Status           DeliveryStatus
	Envelope         DeliveryEnvelope
	IdempotencyKey   string
}

// PlanEventDeliveries applies the kernel-owned event routing policy. It does
// not persist, authorize a host endpoint, or invoke a Worker. Those are
// runtime responsibilities after this plan crosses the package boundary.
func PlanEventDeliveries(request EventRoutingRequest) ([]EventDeliveryPlan, error) {
	entityID := strings.TrimSpace(request.EntityID)
	if entityID == "" {
		return nil, ErrEventRoutingEntityRequired
	}
	if request.Account.ID == "" || request.Account.EntityID != entityID || request.Account.Status != AccountActive {
		return nil, ErrEventRoutingAccountInvalid
	}
	if strings.TrimSpace(request.Event.ContentID) == "" {
		return nil, ErrEventRoutingContentRequired
	}
	if request.Now.IsZero() {
		request.Now = time.Now().UTC()
	}

	plans := make([]EventDeliveryPlan, 0, len(request.Candidates))
	for _, candidate := range request.Candidates {
		if !routeGrantMatches(request, candidate) {
			continue
		}
		keyDigest := sha256.Sum256([]byte(request.Event.ContentID + "\x00" + candidate.Route.ID))
		key := hex.EncodeToString(keyDigest[:])
		deliveryID := "del_" + key[:24]
		plans = append(plans, EventDeliveryPlan{
			DeliveryID:       deliveryID,
			EntityID:         entityID,
			EventID:          request.Event.ContentID,
			ContentID:        request.Event.ContentID,
			RouteID:          candidate.Route.ID,
			GrantID:          candidate.Grant.ID,
			TargetCapability: candidate.Route.TargetCapability,
			Status:           deliveryStatus(candidate.Grant.Approval),
			Envelope: DeliveryEnvelope{
				Version:    "xallet-delivery-v2",
				DeliveryID: deliveryID,
				EntityID:   entityID,
				EventID:    request.Event.ContentID,
				ContentID:  request.Event.ContentID,
				RouteID:    candidate.Route.ID,
				Capability: candidate.Route.TargetCapability,
				Payload:    FilterEventPayload(request.Event, candidate.Grant.AllowedFields),
				CreatedAt:  request.Now,
			},
			IdempotencyKey: key,
		})
	}
	return plans, nil
}

func routeGrantMatches(request EventRoutingRequest, candidate EventRouteCandidate) bool {
	route, grant := candidate.Route, candidate.Grant
	if !route.Enabled || !grant.Enabled || route.ID == "" || route.GrantID != grant.ID {
		return false
	}
	if route.EntityID != request.EntityID || grant.EntityID != request.EntityID ||
		route.AccountLinkID != request.Account.ID || grant.AccountLinkID != request.Account.ID ||
		route.TargetCapability == "" {
		return false
	}
	if route.EventType != "" && route.EventType != request.Event.EventType {
		return false
	}
	return eventTypeAllowed(grant.EventTypes, request.Event.EventType)
}

func eventTypeAllowed(eventTypes []string, eventType string) bool {
	for _, value := range eventTypes {
		if value == "*" || value == eventType {
			return true
		}
	}
	return false
}

func deliveryStatus(approval ApprovalPolicy) DeliveryStatus {
	if approval == ApprovalEveryTime {
		return DeliveryPendingApproval
	}
	return DeliveryQueued
}

// FilterEventPayload projects only the fields named by a Grant. Empty or
// invalid paths produce an empty payload rather than leaking the source event.
func FilterEventPayload(event ChannelEvent, fields []string) map[string]any {
	source := map[string]any{}
	for _, field := range fields {
		if strings.TrimSpace(field) == "" {
			continue
		}
		value, ok := eventField(event, field)
		if ok {
			setEventField(source, strings.Split(field, "."), value)
		}
	}
	return source
}

func eventField(event ChannelEvent, path string) (any, bool) {
	parts := strings.Split(path, ".")
	var value any = map[string]any{
		"id": event.ID, "contentId": event.ContentID, "payloadCid": event.PayloadCID,
		"adapterId": event.AdapterID, "provider": event.Provider,
		"providerAccountId": event.ProviderAccountID, "providerEventId": event.ProviderEventID,
		"upstreamKey": event.UpstreamKey, "identity": event.Identity,
		"sourceNodeId": event.SourceNodeID, "accountBindingId": event.AccountBindingID,
		"channelId": event.ChannelID, "channelName": event.ChannelName,
		"senderId": event.SenderID, "senderName": event.SenderName,
		"eventType": event.EventType, "text": event.Text, "payload": event.Payload,
		"occurredAt": event.OccurredAt, "receivedAt": event.ReceivedAt,
	}
	for _, part := range parts {
		current, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = current[part]
		if !ok {
			return nil, false
		}
	}
	return value, true
}

func setEventField(root map[string]any, parts []string, value any) {
	if len(parts) == 0 {
		return
	}
	current := root
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}
