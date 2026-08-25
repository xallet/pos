package kernel

import (
	"encoding/json"
	"time"
)

// LoadObservationRecord is the neutral durable record for one Worker
// observation on one host Node. Status and kind remain strings here so the
// kernel does not depend on runtime-specific load or Pocket vocabularies.
// Payloads are JSON because process and virtual-machine details are runtime
// owned and may evolve independently of the persistence boundary.
type LoadObservationRecord struct {
	LoadID            string          `json:"loadId"`
	PocketID          string          `json:"pocketId,omitempty"`
	ItemID            string          `json:"itemId,omitempty"`
	Kind              string          `json:"kind,omitempty"`
	ServiceID         string          `json:"serviceId"`
	EntityID          string          `json:"entityId"`
	NodeID            string          `json:"nodeId"`
	PlacementRevision int             `json:"placementRevision"`
	BuilderPackageID  string          `json:"builderPackageId,omitempty"`
	DesiredStatus     string          `json:"desiredStatus"`
	Status            string          `json:"status"`
	Message           string          `json:"message,omitempty"`
	Health            json.RawMessage `json:"health"`
	InstanceCount     int             `json:"instanceCount,omitempty"`
	Process           json.RawMessage `json:"process,omitempty"`
	VirtualMachine    json.RawMessage `json:"virtualMachine,omitempty"`
	ObservedAt        time.Time       `json:"observedAt"`
}

// LoadObservationSummaryRecord is the reduced observation projection used by
// Computer monitoring. It intentionally excludes host-private diagnostics.
type LoadObservationSummaryRecord struct {
	LoadID            string          `json:"loadId"`
	PocketID          string          `json:"pocketId,omitempty"`
	ItemID            string          `json:"itemId,omitempty"`
	Kind              string          `json:"kind,omitempty"`
	ServiceID         string          `json:"serviceId"`
	PlacementRevision int             `json:"placementRevision"`
	BuilderPackageID  string          `json:"builderPackageId,omitempty"`
	DesiredStatus     string          `json:"desiredStatus"`
	Status            string          `json:"status"`
	Health            json.RawMessage `json:"health"`
	InstanceCount     int             `json:"instanceCount,omitempty"`
	ObservedAt        time.Time       `json:"observedAt"`
}

// LoadObservationStore is the durable boundary for host and replicated
// Worker observations. Runtime owns admission, privacy, freshness, and
// placement policy; implementations own the storage mechanism.
type LoadObservationStore interface {
	GetLoadObservation(loadID, nodeID string) (LoadObservationRecord, error)
	ListLoadObservations(loadID string) ([]LoadObservationRecord, error)
	ListComputerLoadObservations(nodeID, entityID string) ([]LoadObservationSummaryRecord, error)
	PutLoadObservation(LoadObservationRecord) error
}
