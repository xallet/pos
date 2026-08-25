package kernel

import (
	"encoding/json"
	"time"
)

// ComputerInventoryRecord is the durable envelope for one Computer's
// privacy-safe observation. The kernel owns the identity and observation
// timestamp; the runtime supplies the versioned graph payload and applies
// provider-specific validation before it reaches this boundary.
type ComputerInventoryRecord struct {
	NodeID     string          `json:"nodeId"`
	EntityID   string          `json:"entityId"`
	Payload    json.RawMessage `json:"payload"`
	ObservedAt time.Time       `json:"observedAt"`
}

// ComputerInventoryStore is the persistence boundary for durable Computer
// graph observations. Implementations may use SQLite, a remote store, or a
// replicated backend; the kernel never depends on that storage mechanism.
type ComputerInventoryStore interface {
	GetComputerInventory(nodeID string) (ComputerInventoryRecord, error)
	ListComputerInventories() ([]ComputerInventoryRecord, error)
	PutComputerInventory(ComputerInventoryRecord) error
}
