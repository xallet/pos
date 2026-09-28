package kernel

import "testing"

type externalObservationStoreProbe struct{}

func (externalObservationStoreProbe) ListExternalRuntimeObservations() ([]ExternalRuntimeObservation, error) {
	return nil, nil
}
func (externalObservationStoreProbe) PutExternalRuntimeObservation(ExternalRuntimeObservation) error {
	return nil
}

func TestExternalObservationStoreIsAStableKernelBoundary(t *testing.T) {
	var _ ExternalObservationStore = externalObservationStoreProbe{}
}
