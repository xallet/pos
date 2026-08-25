package kernel

import "time"

// LoadPlacementRecord is the neutral durable placement declaration for a
// Worker. Runtime owns candidate selection, Package/engine admission, Node
// trust, and failover policy.
type LoadPlacementRecord struct {
	LoadID          string    `json:"loadId"`
	PocketID        string    `json:"pocketId,omitempty"`
	ServiceID       string    `json:"serviceId"`
	EntityID        string    `json:"entityId"`
	TargetNodeID    string    `json:"targetNodeId"`
	GuestComputerID string    `json:"guestComputerId,omitempty"`
	PackageID       string    `json:"packageId,omitempty"`
	EngineID        string    `json:"engineId"`
	Revision        int       `json:"revision"`
	Status          string    `json:"status"`
	Reason          string    `json:"reason"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// LoadPlacementStore is the durable boundary for the current Worker
// placement graph. Runtime retains all placement and recovery decisions.
type LoadPlacementStore interface {
	GetLoadPlacement(loadID string) (LoadPlacementRecord, error)
	ListLoadPlacements() ([]LoadPlacementRecord, error)
	PutLoadPlacement(LoadPlacementRecord) error
}
