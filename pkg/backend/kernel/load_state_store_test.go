package kernel

import "testing"

type loadStateStoreProbe struct{}

func (loadStateStoreProbe) GetLoadState(string) (LoadStateRecord, error) {
	return LoadStateRecord{}, nil
}

func (loadStateStoreProbe) ListLoadStates() ([]LoadStateRecord, error) {
	return nil, nil
}

func (loadStateStoreProbe) PutLoadState(LoadStateRecord) error { return nil }

func (loadStateStoreProbe) DeleteLoadState(string) error { return nil }

func TestLoadStateStoreIsAStableKernelBoundary(t *testing.T) {
	var _ LoadStateStore = loadStateStoreProbe{}
}
