package kernel

var _ LoadPlacementStore = loadPlacementStoreProbe{}

type loadPlacementStoreProbe struct{}

func (loadPlacementStoreProbe) GetLoadPlacement(string) (LoadPlacementRecord, error) {
	return LoadPlacementRecord{}, nil
}

func (loadPlacementStoreProbe) ListLoadPlacements() ([]LoadPlacementRecord, error) {
	return nil, nil
}

func (loadPlacementStoreProbe) PutLoadPlacement(LoadPlacementRecord) error { return nil }
