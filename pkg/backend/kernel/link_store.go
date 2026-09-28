package kernel

import (
	"encoding/json"
	"time"
)

// LinkBindingRecord is the durable, consented association between a Pocket
// Item and a capability context exposed by a Link peer. PackageID identifies
// the observed Package that owns the capability; the kernel does not interpret
// that Package's provider vocabulary.
type LinkBindingRecord struct {
	PocketID       string     `json:"pocketId"`
	ItemID         string     `json:"itemId"`
	ComputerNodeID string     `json:"computerNodeId"`
	PackageID      string     `json:"packageId"`
	ContextID      string     `json:"contextId"`
	LinkNodeID     string     `json:"linkNodeId"`
	Capabilities   []string   `json:"capabilities"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"createdAt"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	ApprovedAt     *time.Time `json:"approvedAt,omitempty"`
	RejectedAt     *time.Time `json:"rejectedAt,omitempty"`
	ReleasedAt     *time.Time `json:"releasedAt,omitempty"`
}

// LinkBindingStore persists consented capability-context selections. Runtime
// policy decides eligibility, approval, signatures, and routing.
type LinkBindingStore interface {
	GetLinkBinding(pocketID, itemID string) (LinkBindingRecord, bool, error)
	PutLinkBinding(LinkBindingRecord) error
}

// LinkCommandRecord is the durable kernel envelope for one opaque Link-peer
// command. Payload interpretation belongs to the selected Package.
type LinkCommandRecord struct {
	ID          string          `json:"id"`
	PocketID    string          `json:"pocketId"`
	ItemID      string          `json:"itemId"`
	LoadID      string          `json:"loadId"`
	ContextID   string          `json:"contextId"`
	LinkNodeID  string          `json:"linkNodeId"`
	Capability  string          `json:"capability"`
	Payload     json.RawMessage `json:"payload"`
	Status      string          `json:"status"`
	ExpiresAt   time.Time       `json:"expiresAt"`
	Result      string          `json:"result,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
	CompletedAt *time.Time      `json:"completedAt,omitempty"`
}

// LinkCommandStore owns durable queueing and claiming for Link peers. The
// runtime admits commands; this boundary only persists and claims them.
type LinkCommandStore interface {
	PutLinkCommand(LinkCommandRecord) error
	ExpireLinkCommands(now time.Time) error
	ClaimLinkCommands(linkNodeID, contextID string, now time.Time) ([]LinkCommandRecord, error)
	GetLinkCommand(id string) (LinkCommandRecord, error)
	UpdateLinkCommand(LinkCommandRecord) error
}
