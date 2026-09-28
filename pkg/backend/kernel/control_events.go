package kernel

import "time"

type ControlEventKind string

const (
	ControlEventNodeRegistered              ControlEventKind = "NODE_REGISTERED"
	ControlEventNodeSeen                    ControlEventKind = "NODE_SEEN"
	ControlEventLinkContextAvailable        ControlEventKind = "LINK_CONTEXT_AVAILABLE"
	ControlEventWorkerEvent                 ControlEventKind = "WORKER_EVENT"
	ControlEventEntityUpdated               ControlEventKind = "ENTITY_UPDATED"
	ControlEventAccountLinkUpdated          ControlEventKind = "ACCOUNT_LINK_UPDATED"
	ControlEventAccountBindingUpdated       ControlEventKind = "ACCOUNT_BINDING_UPDATED"
	ControlEventNodeEndpointUpdated         ControlEventKind = "NODE_ENDPOINT_UPDATED"
	ControlEventGrantUpdated                ControlEventKind = "GRANT_UPDATED"
	ControlEventRouteUpdated                ControlEventKind = "ROUTE_UPDATED"
	ControlEventDeliveryStatusChanged       ControlEventKind = "DELIVERY_STATUS_CHANGED"
	ControlEventProfileEstablished          ControlEventKind = "PROFILE_ESTABLISHED"
	ControlEventRouteLeaseUpdated           ControlEventKind = "ROUTE_LEASE_UPDATED"
	ControlEventHostRuntimeInventoryUpdated ControlEventKind = "HOST_RUNTIME_INVENTORY_UPDATED"
	ControlEventComputerHealthChanged       ControlEventKind = "COMPUTER_HEALTH_CHANGED"
	ControlEventLoadPlacementUpdated        ControlEventKind = "LOAD_PLACEMENT_UPDATED"
	ControlEventLinkContextHealthChanged    ControlEventKind = "LINK_CONTEXT_HEALTH_CHANGED"
)

// ControlEvent is the durable, provider-neutral event used for operator
// subscriptions and cross-Node synchronization.
type ControlEvent struct {
	ID            string           `json:"id"`
	EntityID      string           `json:"entityId"`
	NodeID        string           `json:"nodeId,omitempty"`
	SourceNodeID  string           `json:"sourceNodeId,omitempty"`
	SourceEventID string           `json:"sourceEventId,omitempty"`
	Kind          ControlEventKind `json:"kind"`
	Payload       map[string]any   `json:"payload,omitempty"`
	OccurredAt    time.Time        `json:"occurredAt"`
}

type SyncEventBatchInput struct {
	SourceNodeID string         `json:"sourceNodeId"`
	Events       []ControlEvent `json:"events"`
	Cursor       string         `json:"cursor,omitempty"`
}

type SyncEventBatchResult struct {
	Ingested   []ControlEvent `json:"ingested"`
	Duplicates []string       `json:"duplicates"`
	NextCursor string         `json:"nextCursor,omitempty"`
}
