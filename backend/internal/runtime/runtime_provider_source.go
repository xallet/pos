package runtime

import (
	"errors"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// runtimeProviderSource adapts kernel inventory observations to the narrow
// HTTP Interface Package source. Runtime provider HTTP behavior is not owned
// by the kernel.
type runtimeProviderSource struct{ server *Server }

func (source runtimeProviderSource) RuntimeProviders() ([]httpinterface.RuntimeProviderView, error) {
	if source.server == nil {
		return nil, errors.New("runtime provider source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return nil, errors.New("routing unavailable")
	}
	inventories, err := control.ListHostRuntimeInventories()
	if err != nil {
		return nil, err
	}
	values := make([]httpinterface.RuntimeProviderView, 0)
	for _, inventory := range inventories {
		for _, provider := range inventory.Engines {
			values = append(values, httpinterface.RuntimeProviderView{
				Schema: "xallet.runtime.provider.v1", NodeID: inventory.NodeID,
				EntityID: inventory.EntityID, ProviderID: string(provider.EngineID),
				Health: provider.Health, Available: provider.Available,
				Version: provider.Version, Platform: provider.Platform,
				Interfaces:   append([]string(nil), provider.Interfaces...),
				Capabilities: append([]string(nil), provider.Capabilities...),
				Limitations:  append([]string(nil), provider.Limitations...),
				Error:        provider.Error, ObservedAt: provider.ObservedAt,
			})
		}
	}
	return values, nil
}
