package kernel

import (
	"encoding/json"
	"time"
)

// BrowserBindingRecord is the durable, consented association between a
// Pocket Item and a browser Link context. It contains routing identities only;
// browser profiles, URLs, tabs, cookies, and tokens remain outside the kernel.
type BrowserBindingRecord struct {
	PocketID         string     `json:"pocketId"`
	ItemID           string     `json:"itemId"`
	ComputerNodeID   string     `json:"computerNodeId"`
	ManagerPackageID string     `json:"managerPackageId"`
	ContextID        string     `json:"contextId"`
	LinkNodeID       string     `json:"linkNodeId"`
	Capabilities     []string   `json:"capabilities"`
	Status           string     `json:"status"`
	CreatedAt        time.Time  `json:"createdAt"`
	UpdatedAt        time.Time  `json:"updatedAt"`
	ApprovedAt       *time.Time `json:"approvedAt,omitempty"`
	RejectedAt       *time.Time `json:"rejectedAt,omitempty"`
	ReleasedAt       *time.Time `json:"releasedAt,omitempty"`
}

// BrowserBindingStore persists consented browser context selections. Runtime
// code owns context eligibility, approval policy, and Link authentication.
type BrowserBindingStore interface {
	GetBrowserBinding(pocketID, itemID string) (BrowserBindingRecord, bool, error)
	PutBrowserBinding(BrowserBindingRecord) error
}

// BrowserInboxCommandRecord is the durable kernel envelope for one browser
// Link command. Payload interpretation and command authorization remain
// protocol/runtime concerns.
type BrowserInboxCommandRecord struct {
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

// BrowserInboxStore owns durable queueing and claiming for browser Link
// commands. The runtime decides whether a command may be queued or completed.
type BrowserInboxStore interface {
	PutBrowserInboxCommand(BrowserInboxCommandRecord) error
	ExpireBrowserInboxCommands(now time.Time) error
	ClaimBrowserInboxCommands(linkNodeID, contextID string, now time.Time) ([]BrowserInboxCommandRecord, error)
	GetBrowserInboxCommand(id string) (BrowserInboxCommandRecord, error)
	UpdateBrowserInboxCommand(BrowserInboxCommandRecord) error
}
