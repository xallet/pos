package kernel

import "testing"

type observationGrantStoreProbe struct{}

func (observationGrantStoreProbe) GetObservationGrant(string) (ObservationGrant, error) {
	return ObservationGrant{}, nil
}
func (observationGrantStoreProbe) FindObservationGrant(string, string, string) (ObservationGrant, error) {
	return ObservationGrant{}, nil
}
func (observationGrantStoreProbe) ListObservationGrants(string) ([]ObservationGrant, error) {
	return nil, nil
}
func (observationGrantStoreProbe) PutObservationGrant(ObservationGrant) error { return nil }

func TestObservationGrantStoreIsAStableKernelBoundary(t *testing.T) {
	var _ ObservationGrantStore = observationGrantStoreProbe{}
}
