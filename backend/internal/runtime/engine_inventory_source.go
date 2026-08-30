package runtime

import (
	"context"
	"encoding/json"
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// engineInventorySource adapts OCI engine observations to the Runtime HTTP
// Interface Package. It retains the kernel work needed after an observation:
// publish the Computer record and wake reconciliation on explicit refresh.
type engineInventorySource struct{ server *Server }

func (source engineInventorySource) EngineInventories(ctx context.Context, refresh bool) ([]json.RawMessage, error) {
	if source.server == nil {
		return nil, errors.New("engine inventory source unavailable")
	}
	var inventories []EngineInventory
	if refresh {
		inventories = source.server.supervisor.ProbeEngineInventory(ctx)
		if err := source.server.publishRuntimeInventory(ctx, inventories); err != nil {
			return nil, errors.New("refresh Computer inventory: " + err.Error())
		}
	} else {
		inventories = source.server.supervisor.engineInventory(ctx)
		// Preserve the legacy route's best-effort inventory publication.
		_ = source.server.publishRuntimeInventory(ctx, inventories)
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

var _ httpinterface.EngineInventorySource = engineInventorySource{}
