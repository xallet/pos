package kernel

import (
	"testing"
	"time"
)

type eventStoreProbe struct{}

func (eventStoreProbe) AppendCanonicalEvent(CanonicalEvent) (bool, error) { return false, nil }
func (eventStoreProbe) AppendEventObservation(EventObservation) (bool, error) {
	return false, nil
}
func (eventStoreProbe) AppendChannelEvent(ChannelEvent, string) (bool, error) { return false, nil }
func (eventStoreProbe) ListCanonicalEvents(int) ([]CanonicalEvent, error)     { return nil, nil }
func (eventStoreProbe) GetCanonicalEvent(string) (CanonicalEvent, error) {
	return CanonicalEvent{}, nil
}
func (eventStoreProbe) ListEventObservations(string) ([]EventObservation, error) {
	return nil, nil
}
func (eventStoreProbe) PutQuarantinedEvent(QuarantinedEvent) (bool, error) { return false, nil }
func (eventStoreProbe) ListQuarantinedEvents() ([]QuarantinedEvent, error) { return nil, nil }
func (eventStoreProbe) GetUnresolvedQuarantinedEvent(string) (QuarantinedEvent, error) {
	return QuarantinedEvent{}, nil
}
func (eventStoreProbe) ResolveQuarantinedEvent(string, time.Time) error { return nil }

func TestEventStoreIsAStableKernelBoundary(t *testing.T) {
	var _ EventStore = eventStoreProbe{}
}
