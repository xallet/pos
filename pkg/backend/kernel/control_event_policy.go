package kernel

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

const (
	MaxControlEventBatch       = 500
	maxControlEventPayloadSize = 16 << 10
)

var ErrInvalidControlEvent = errors.New("invalid control event")

type ControlEventIngestionRequest struct {
	Source              NodeRecord
	Batch               SyncEventBatchInput
	KnownSourceEventIDs []string
	Now                 time.Time
}

type controlEventPayloadShape uint8

const (
	controlEventPayloadScalar controlEventPayloadShape = iota
	controlEventPayloadStringList
)

// controlEventPayloadShapes is intentionally closed and kind-specific. A
// control event is a privacy-safe invalidation or status fact, never a channel
// for provider records, Worker messages, native diagnostics, or secret
// references.
var controlEventPayloadShapes = map[ControlEventKind]map[string]controlEventPayloadShape{
	ControlEventNodeRegistered: {
		"nodeKind": controlEventPayloadScalar, "peerRole": controlEventPayloadScalar,
		"parentNodeId": controlEventPayloadScalar, "placement": controlEventPayloadScalar,
		"platform": controlEventPayloadScalar, "capabilities": controlEventPayloadStringList,
		"trustLevel": controlEventPayloadScalar, "syncCursor": controlEventPayloadScalar,
	},
	ControlEventNodeSeen: {
		"nodeKind": controlEventPayloadScalar, "peerRole": controlEventPayloadScalar,
		"parentNodeId": controlEventPayloadScalar, "placement": controlEventPayloadScalar,
		"platform": controlEventPayloadScalar, "capabilities": controlEventPayloadStringList,
		"trustLevel": controlEventPayloadScalar, "syncCursor": controlEventPayloadScalar,
	},
	ControlEventLinkContextAvailable: {
		"packageId": controlEventPayloadScalar, "contextId": controlEventPayloadScalar,
		"capabilities": controlEventPayloadStringList,
	},
	ControlEventWorkerEvent: {
		"schema": controlEventPayloadScalar, "eventId": controlEventPayloadScalar,
		"type": controlEventPayloadScalar, "packageId": controlEventPayloadScalar,
		"workerId": controlEventPayloadScalar, "loadId": controlEventPayloadScalar,
		"status": controlEventPayloadScalar, "nodeId": controlEventPayloadScalar,
		"occurredAt": controlEventPayloadScalar,
	},
	ControlEventEntityUpdated: {
		"coordinatorNodeId": controlEventPayloadScalar,
	},
	ControlEventAccountLinkUpdated: {
		"accountLinkId": controlEventPayloadScalar,
	},
	ControlEventAccountBindingUpdated: {
		"bindingId": controlEventPayloadScalar, "accountLinkId": controlEventPayloadScalar,
		"nodeId": controlEventPayloadScalar, "status": controlEventPayloadScalar,
	},
	ControlEventNodeEndpointUpdated: {
		"endpointId": controlEventPayloadScalar, "nodeId": controlEventPayloadScalar,
	},
	ControlEventGrantUpdated: {
		"grantId": controlEventPayloadScalar, "status": controlEventPayloadScalar,
	},
	ControlEventRouteUpdated: {
		"routeId": controlEventPayloadScalar,
	},
	ControlEventDeliveryStatusChanged: {
		"deliveryId": controlEventPayloadScalar, "action": controlEventPayloadScalar,
		"status": controlEventPayloadScalar,
	},
	ControlEventProfileEstablished: {
		"identityId": controlEventPayloadScalar,
	},
	ControlEventRouteLeaseUpdated: {
		"routeLeaseId": controlEventPayloadScalar,
	},
	ControlEventHostRuntimeInventoryUpdated: {
		"nodeId": controlEventPayloadScalar,
	},
	ControlEventComputerHealthChanged: {
		"nodeId": controlEventPayloadScalar, "previousStatus": controlEventPayloadScalar,
		"status": controlEventPayloadScalar, "previousPlacementReady": controlEventPayloadScalar,
		"placementReady": controlEventPayloadScalar, "resourcePressureKnown": controlEventPayloadScalar,
	},
	ControlEventLoadPlacementUpdated: {
		"loadId": controlEventPayloadScalar,
	},
	ControlEventLinkContextHealthChanged: {
		"nodeId": controlEventPayloadScalar, "staleContextCount": controlEventPayloadScalar,
	},
}

// ControlEventKindSelected reports whether the kernel admits a kind to the
// durable subscription and Node-sync stream.
func ControlEventKindSelected(kind string) bool {
	_, selected := controlEventPayloadShapes[ControlEventKind(strings.TrimSpace(kind))]
	return selected
}

// PlanControlEvent is the pure selection and privacy policy for one durable
// control event. Local callers may leave ID empty for the store to allocate;
// synchronized callers move the remote ID into SourceEventID first.
func PlanControlEvent(candidate ControlEvent) (ControlEvent, bool, error) {
	candidate.Kind = ControlEventKind(strings.TrimSpace(string(candidate.Kind)))
	shapes, selected := controlEventPayloadShapes[candidate.Kind]
	if !selected {
		return ControlEvent{}, false, nil
	}
	candidate.ID = strings.TrimSpace(candidate.ID)
	candidate.EntityID = strings.TrimSpace(candidate.EntityID)
	candidate.NodeID = strings.TrimSpace(candidate.NodeID)
	candidate.SourceNodeID = strings.TrimSpace(candidate.SourceNodeID)
	candidate.SourceEventID = strings.TrimSpace(candidate.SourceEventID)
	if candidate.ID != "" && !validControlEventIdentity(candidate.ID) {
		return ControlEvent{}, true, fmt.Errorf("%w: id is invalid", ErrInvalidControlEvent)
	}
	if !validControlEventIdentity(candidate.EntityID) {
		return ControlEvent{}, true, fmt.Errorf("%w: entityId is invalid", ErrInvalidControlEvent)
	}
	for label, value := range map[string]string{
		"nodeId": candidate.NodeID, "sourceNodeId": candidate.SourceNodeID, "sourceEventId": candidate.SourceEventID,
	} {
		if value != "" && !validControlEventIdentity(value) {
			return ControlEvent{}, true, fmt.Errorf("%w: %s is invalid", ErrInvalidControlEvent, label)
		}
	}
	if candidate.OccurredAt.IsZero() {
		return ControlEvent{}, true, fmt.Errorf("%w: occurrence time is required", ErrInvalidControlEvent)
	}
	candidate.OccurredAt = candidate.OccurredAt.UTC()
	candidate.Payload = projectControlEventPayload(candidate.Payload, shapes)
	return candidate, true, nil
}

func projectControlEventPayload(payload map[string]any, shapes map[string]controlEventPayloadShape) map[string]any {
	if len(payload) == 0 || len(shapes) == 0 {
		return nil
	}
	projected := make(map[string]any, len(payload))
	for key, value := range payload {
		shape, allowed := shapes[key]
		if !allowed {
			continue
		}
		var safe any
		var ok bool
		switch shape {
		case controlEventPayloadScalar:
			safe, ok = projectBoundedScalar(value)
		case controlEventPayloadStringList:
			safe, ok = projectBoundedStringList(value)
		}
		if ok {
			projected[key] = safe
		}
	}
	if len(projected) == 0 {
		return nil
	}
	encoded, err := json.Marshal(projected)
	if err != nil || len(encoded) > maxControlEventPayloadSize {
		return nil
	}
	return projected
}

// ControlEventIngestionPlan is the normalized kernel decision before the
// runtime assigns local cursor IDs and persists the batch.
type ControlEventIngestionPlan struct {
	Events     []ControlEvent
	Duplicates []string
	Source     NodeRecord
}

// PlanControlEventIngestion validates source trust, Entity scope, event
// identity, replay state, provenance, and peer cursor advancement. Local ID
// allocation, wakeups, and durable storage remain adapter mechanics.
func PlanControlEventIngestion(request ControlEventIngestionRequest) (ControlEventIngestionPlan, error) {
	request.Batch.SourceNodeID = strings.TrimSpace(request.Batch.SourceNodeID)
	if request.Source.NodeID == "" || request.Batch.SourceNodeID != request.Source.NodeID {
		return ControlEventIngestionPlan{}, fmt.Errorf("%w: source Node does not match the batch", ErrInvalidControlEvent)
	}
	if err := AdmitNode(request.Source, NodeAdmissionRequest{EntityID: request.Source.EntityID, Class: NodeAdmissionAny, Trust: NodeTrustControl}); err != nil {
		return ControlEventIngestionPlan{}, err
	}
	if len(request.Batch.Events) == 0 || len(request.Batch.Events) > MaxControlEventBatch {
		return ControlEventIngestionPlan{}, fmt.Errorf("%w: events must contain between one and %d records", ErrInvalidControlEvent, MaxControlEventBatch)
	}
	if request.Now.IsZero() {
		return ControlEventIngestionPlan{}, fmt.Errorf("%w: ingestion time is required", ErrInvalidControlEvent)
	}
	now := request.Now.UTC()
	request.Batch.Cursor = strings.TrimSpace(request.Batch.Cursor)
	if request.Batch.Cursor != "" && !validControlEventIdentity(request.Batch.Cursor) {
		return ControlEventIngestionPlan{}, fmt.Errorf("%w: cursor is invalid", ErrInvalidControlEvent)
	}
	known := make(map[string]struct{}, len(request.KnownSourceEventIDs)+len(request.Batch.Events))
	for _, id := range request.KnownSourceEventIDs {
		if id = strings.TrimSpace(id); id != "" {
			known[id] = struct{}{}
		}
	}
	plan := ControlEventIngestionPlan{
		Events:     make([]ControlEvent, 0, len(request.Batch.Events)),
		Duplicates: make([]string, 0), Source: request.Source,
	}
	for _, incoming := range request.Batch.Events {
		incoming.ID = strings.TrimSpace(incoming.ID)
		incoming.EntityID = strings.TrimSpace(incoming.EntityID)
		if err := validateInboundControlEvent(request.Source, incoming); err != nil {
			return ControlEventIngestionPlan{}, err
		}
		sourceEventID := incoming.ID
		incoming.ID = ""
		if incoming.NodeID == "" {
			incoming.NodeID = request.Source.NodeID
		}
		incoming.SourceNodeID = request.Source.NodeID
		incoming.SourceEventID = sourceEventID
		if incoming.OccurredAt.IsZero() {
			incoming.OccurredAt = now
		} else {
			incoming.OccurredAt = incoming.OccurredAt.UTC()
		}
		normalized, selected, err := PlanControlEvent(incoming)
		if err != nil {
			return ControlEventIngestionPlan{}, err
		}
		if !selected {
			return ControlEventIngestionPlan{}, fmt.Errorf("%w: kind is not selected", ErrInvalidControlEvent)
		}
		if _, duplicate := known[sourceEventID]; duplicate {
			plan.Duplicates = append(plan.Duplicates, sourceEventID)
			continue
		}
		known[sourceEventID] = struct{}{}
		plan.Events = append(plan.Events, normalized)
	}
	plan.Source.LastSeen = now
	plan.Source.UpdatedAt = now
	plan.Source.SyncCursor = request.Batch.Cursor
	if plan.Source.SyncCursor == "" {
		plan.Source.SyncCursor = strings.TrimSpace(request.Batch.Events[len(request.Batch.Events)-1].ID)
	}
	return plan, nil
}

func validateInboundControlEvent(source NodeRecord, event ControlEvent) error {
	if !validControlEventIdentity(event.ID) {
		return fmt.Errorf("%w: id is invalid", ErrInvalidControlEvent)
	}
	if !validControlEventIdentity(event.EntityID) {
		return fmt.Errorf("%w: entityId is invalid", ErrInvalidControlEvent)
	}
	if event.EntityID != source.EntityID {
		return fmt.Errorf("%w: entityId does not match source Node", ErrInvalidControlEvent)
	}
	return nil
}

func validControlEventIdentity(value string) bool {
	value = strings.TrimSpace(value)
	return value != "" && len(value) <= 512 && strings.IndexFunc(value, unicode.IsControl) < 0
}
