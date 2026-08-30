package runtime

import (
	"context"
	"encoding/json"
	"errors"
)

// runtimeInventorySource adapts privacy-safe Computer observations to the
// HTTP Interface Package without exposing a Store, supervisor, or provider
// implementation to that package.
type runtimeInventorySource struct{ server *Server }

func (source runtimeInventorySource) RuntimeInventories() ([]json.RawMessage, error) {
	if source.server == nil {
		return nil, errors.New("runtime inventory source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return nil, errors.New("routing unavailable")
	}
	inventories, err := control.ListHostRuntimeInventories()
	if err != nil {
		return nil, err
	}
	values := make([]json.RawMessage, 0, len(inventories))
	for _, inventory := range inventories {
		value, err := json.Marshal(inventory)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func (source runtimeInventorySource) RefreshLocalRuntimeInventory(ctx context.Context) (json.RawMessage, error) {
	if source.server == nil {
		return nil, errors.New("runtime inventory source unavailable")
	}
	value, err := source.server.PublishLocalRuntimeInventory(ctx)
	if err != nil {
		return nil, err
	}
	// Explicit observation refreshes must immediately influence desired-state
	// reconciliation, but that runtime concern remains behind the source.
	source.server.supervisor.WakeReconciler()
	return json.Marshal(value)
}
