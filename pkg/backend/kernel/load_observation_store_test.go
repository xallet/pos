package kernel

import "time"

var _ LoadObservationStore = loadObservationStoreProbe{}

type loadObservationStoreProbe struct{}

func (loadObservationStoreProbe) GetLoadObservation(string, string) (LoadObservationRecord, error) {
	return LoadObservationRecord{}, nil
}

func (loadObservationStoreProbe) ListLoadObservations(string) ([]LoadObservationRecord, error) {
	return nil, nil
}

func (loadObservationStoreProbe) ListComputerLoadObservations(string, string) ([]LoadObservationSummaryRecord, error) {
	return nil, nil
}

func (loadObservationStoreProbe) PutLoadObservation(LoadObservationRecord) error { return nil }

var _ = time.Time{}
