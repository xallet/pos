package kernel

import (
	"context"
	"testing"
)

type controlEventStoreProbe struct{}

func (controlEventStoreProbe) ListControlEvents(string, int) []ControlEvent { return nil }
func (controlEventStoreProbe) WaitForControlEvents(context.Context, string, int) ([]ControlEvent, error) {
	return nil, nil
}
func (controlEventStoreProbe) IngestControlEvents(SyncEventBatchInput) (SyncEventBatchResult, error) {
	return SyncEventBatchResult{}, nil
}

func TestControlEventStoreIsAStableKernelBoundary(t *testing.T) {
	var _ ControlEventStore = controlEventStoreProbe{}
}
