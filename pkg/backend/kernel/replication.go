package kernel

import (
	"encoding/json"
	"time"
)

// ReplicationEvent is the neutral append-only change record exchanged between
// trusted Nodes. The resource body is interpreted by the owning kernel domain;
// provider payloads do not become part of this transport record.
type ReplicationEvent struct {
	ID           string          `json:"id"`
	Cursor       int64           `json:"cursor"`
	OriginNodeID string          `json:"originNodeId"`
	EntityID     string          `json:"entityId"`
	Kind         string          `json:"kind"`
	ResourceID   string          `json:"resourceId"`
	Body         json.RawMessage `json:"body"`
	OccurredAt   time.Time       `json:"occurredAt"`
}

type ReplicationBatchInput struct {
	SourceNodeID string             `json:"sourceNodeId"`
	Events       []ReplicationEvent `json:"events"`
	Signature    string             `json:"signature"`
}

type ReplicationBatchResult struct {
	Applied    []string `json:"applied"`
	Duplicates []string `json:"duplicates"`
	Ignored    []string `json:"ignored"`
	NextCursor int64    `json:"nextCursor"`
}

type ReplicationPeerState struct {
	NodeID     string     `json:"nodeId"`
	PullCursor int64      `json:"pullCursor"`
	PushCursor int64      `json:"pushCursor"`
	LastError  string     `json:"lastError,omitempty"`
	LastSyncAt *time.Time `json:"lastSyncAt,omitempty"`
}

// ReplicationVersion is the durable ordering metadata for one replicated
// resource. The runtime may store it in any persistence backend, but the
// kernel owns the deterministic ordering rule.
type ReplicationVersion struct {
	OccurredAt   time.Time `json:"occurredAt"`
	OriginNodeID string    `json:"originNodeId"`
}

// ReplicationEventWins applies the kernel's deterministic last-write-wins
// ordering. A later event wins; equal timestamps use the origin Node ID as a
// stable tie-breaker. A missing current version means the resource is new.
func ReplicationEventWins(event ReplicationEvent, current *ReplicationVersion) bool {
	if current == nil {
		return true
	}
	if event.OccurredAt.After(current.OccurredAt) {
		return true
	}
	return event.OccurredAt.Equal(current.OccurredAt) && event.OriginNodeID > current.OriginNodeID
}

// ReplicationRevisionWins applies explicit domain revision ordering. A
// revision is stronger than wall-clock ordering: newer placement revisions
// must not be replaced by delayed observations from an older placement.
func ReplicationRevisionWins(incoming int, current *int) bool {
	if current == nil {
		return true
	}
	return incoming > *current
}
