package kernel

import "time"

type ControlEventKind string

const (
	ControlEventNodeRegistered          ControlEventKind = "NODE_REGISTERED"
	ControlEventNodeSeen                ControlEventKind = "NODE_SEEN"
	ControlEventBrowserContextAvailable ControlEventKind = "BROWSER_CONTEXT_AVAILABLE"
	ControlEventWorkerEvent             ControlEventKind = "WORKER_EVENT"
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
