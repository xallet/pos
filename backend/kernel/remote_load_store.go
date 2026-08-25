package kernel

import "time"

// RemoteLoadCommandRecord is the neutral durable receipt for a signed
// host-to-host Worker command. Signature validation, placement admission, and
// activation remain runtime policy.
type RemoteLoadCommandRecord struct {
	ID                string    `json:"id"`
	SourceNodeID      string    `json:"sourceNodeId"`
	TargetNodeID      string    `json:"targetNodeId"`
	LoadID            string    `json:"loadId"`
	PocketID          string    `json:"pocketId,omitempty"`
	GuestComputerID   string    `json:"guestComputerId,omitempty"`
	ServiceID         string    `json:"serviceId"`
	PackageID         string    `json:"packageId,omitempty"`
	EngineID          string    `json:"engineId"`
	PlacementRevision int       `json:"placementRevision"`
	DesiredStatus     string    `json:"desiredStatus"`
	ApprovalID        string    `json:"approvalId,omitempty"`
	IdempotencyKey    string    `json:"idempotencyKey"`
	Status            string    `json:"status"`
	AcceptedAt        time.Time `json:"acceptedAt"`
}

// RemoteLoadCommandStore is the persistence boundary for accepted signed
// commands between host Nodes. Runtime owns command admission and execution;
// the store only records the idempotent receipt and lifecycle status.
type RemoteLoadCommandStore interface {
	GetRemoteLoadCommand(idempotencyKey string) (RemoteLoadCommandRecord, error)
	PutRemoteLoadCommand(RemoteLoadCommandRecord) error
	UpdateRemoteLoadCommandStatus(id, status string) error
}
