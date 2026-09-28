package nodecontrol

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ReplicationPullRequest asks a trusted Node for bounded replication events.
// Signature proves the durable replication authorization; mutual TLS binds the
// source Node to the connection carrying it.
type ReplicationPullRequest struct {
	SourceNodeID string `json:"sourceNodeId"`
	After        string `json:"after"`
	Limit        int    `json:"limit"`
	Signature    string `json:"signature"`
}

func (request ReplicationPullRequest) Validate() error {
	if strings.TrimSpace(request.SourceNodeID) == "" {
		return fmt.Errorf("replication pull source Node ID is required")
	}
	if _, err := strconv.ParseInt(request.After, 10, 64); err != nil || strings.HasPrefix(request.After, "-") {
		return fmt.Errorf("replication pull cursor is invalid")
	}
	if request.Limit < 1 || request.Limit > 500 {
		return fmt.Errorf("replication pull limit is invalid")
	}
	if strings.TrimSpace(request.Signature) == "" {
		return fmt.Errorf("replication pull signature is required")
	}
	return nil
}

// ReplicationEvent is the transport projection of one neutral kernel change.
// The body remains opaque to this wire contract and is interpreted only by the
// target's owning kernel domain.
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

// ReplicationPullResponse returns events plus the source signature required
// by the receiving kernel before it materializes them.
type ReplicationPullResponse struct {
	SourceNodeID string             `json:"sourceNodeId"`
	Events       []ReplicationEvent `json:"events"`
	Signature    string             `json:"signature"`
	NextCursor   int64              `json:"nextCursor"`
}

// ReplicationPushRequest carries events whose source signature must be
// verified by the receiving kernel before any state is applied.
type ReplicationPushRequest struct {
	SourceNodeID string             `json:"sourceNodeId"`
	Events       []ReplicationEvent `json:"events"`
	Signature    string             `json:"signature"`
}

func (request ReplicationPushRequest) Validate() error {
	if strings.TrimSpace(request.SourceNodeID) == "" {
		return fmt.Errorf("replication push source Node ID is required")
	}
	if strings.TrimSpace(request.Signature) == "" {
		return fmt.Errorf("replication push signature is required")
	}
	for _, event := range request.Events {
		if strings.TrimSpace(event.ID) == "" || strings.TrimSpace(event.OriginNodeID) == "" ||
			strings.TrimSpace(event.EntityID) == "" || strings.TrimSpace(event.Kind) == "" ||
			strings.TrimSpace(event.ResourceID) == "" || len(event.Body) == 0 || !json.Valid(event.Body) || event.OccurredAt.IsZero() {
			return fmt.Errorf("replication push event is invalid")
		}
	}
	return nil
}

type ReplicationPushResponse struct {
	Applied    []string `json:"applied"`
	Duplicates []string `json:"duplicates"`
	Ignored    []string `json:"ignored"`
	NextCursor int64    `json:"nextCursor"`
}
