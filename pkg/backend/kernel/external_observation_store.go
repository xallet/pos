package kernel

import (
	"encoding/json"
	"time"
)

// ExternalRuntimeObservation is an opaque observation retained outside the
// trusted Computer graph. The kernel records provenance and timing but does
// not interpret the provider or Package payload.
type ExternalRuntimeObservation struct {
	ID              string          `json:"id"`
	EntityID        string          `json:"entityId"`
	NodeID          string          `json:"nodeId"`
	SourcePackageID string          `json:"sourcePackageId"`
	Payload         json.RawMessage `json:"payload"`
	ObservedAt      time.Time       `json:"observedAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
}

// ExternalObservationStore is the durable boundary for opaque observations
// that must remain reviewable without entering the trusted graph.
type ExternalObservationStore interface {
	ListExternalRuntimeObservations() ([]ExternalRuntimeObservation, error)
	PutExternalRuntimeObservation(ExternalRuntimeObservation) error
}
