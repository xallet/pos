package runtime

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	ociProtocol "github.com/akive/xallet/backend/protocol/oci"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// observeOCIEnginePackage asks the selected OCI Manager Package for typed
// engine facts. Engine command lookup, health checks, and output parsing stay
// inside that Package process; this adapter only translates the protocol into
// the runtime placement model.
func observeOCIEnginePackage(ctx context.Context, invoker PluginInvoker, packageID string) []EngineInventory {
	ids := []EngineID{EngineDocker, EnginePodman, EngineAppleContainer}
	inventories := make([]EngineInventory, 0, len(ids))
	for _, id := range ids {
		probeContext := ctx
		if probeContext == nil {
			probeContext = context.Background()
		}
		probeContext, cancel := context.WithTimeout(probeContext, 5*time.Second)
		request := ociProtocol.NewRequest("engine-probe:"+string(id), string(id), ociProtocol.OperationProbe)
		payload, err := json.Marshal(request)
		if err != nil {
			cancel()
			inventories = append(inventories, unavailableEngine(id, time.Now().UTC(), "encode OCI Manager probe: "+err.Error()))
			continue
		}
		invocation := PluginInvocation{
			Operation: pluginprotocol.OperationObserve,
			Kind:      pluginprotocol.KindManager,
			PackageID: packageID,
			Load:      Manifest{ID: "engine-observation:" + string(id), ItemID: string(id)},
			Driver:    &Driver{Component: "oci-manager"},
			Intent:    payload,
		}
		invocation, err = admitPackageInvocation(invocation, invoker, packageprotocol.RoleManager)
		if err != nil {
			cancel()
			inventories = append(inventories, unavailableEngine(id, time.Now().UTC(), "OCI Manager admission failed: "+err.Error()))
			continue
		}
		result, err := invoker.Invoke(probeContext, invocation)
		cancel()
		if err != nil {
			inventories = append(inventories, unavailableEngine(id, time.Now().UTC(), "OCI Manager probe failed: "+err.Error()))
			continue
		}
		var response ociProtocol.Response
		if len(result.Payload) == 0 || json.Unmarshal(result.Payload, &response) != nil || response.Engine == nil {
			inventories = append(inventories, unavailableEngine(id, time.Now().UTC(), "OCI Manager returned no typed engine observation"))
			continue
		}
		observation := response.Engine
		engineID := id
		if strings.TrimSpace(observation.EngineID) != "" {
			engineID = EngineID(observation.EngineID)
		}
		inventories = append(inventories, EngineInventory{
			EngineID: engineID, Available: observation.Available, Health: observation.Health,
			Version: observation.Version, Platform: observation.Platform, Rootless: observation.Rootless,
			Interfaces: append([]string(nil), observation.Interfaces...), Capabilities: append([]string(nil), observation.Capabilities...),
			Limitations: append([]string(nil), observation.Limitations...), Error: observation.Error, ObservedAt: observation.ObservedAt,
		})
	}
	sort.Slice(inventories, func(i, j int) bool {
		return enginePriority(inventories[i].EngineID) < enginePriority(inventories[j].EngineID)
	})
	return inventories
}

func (s *Supervisor) ProbeEngineInventory(ctx context.Context) []EngineInventory {
	if s == nil {
		return nil
	}
	if s.ociManagerPackage != nil {
		return observeOCIEnginePackage(ctx, s.ociManagerPackage, s.ociManagerPackageID)
	}
	if s.allowOCIFallback.Load() {
		return s.engines.ProbeAll(ctx)
	}
	return nil
}

func (s *Supervisor) engineInventory(ctx context.Context) []EngineInventory {
	if s == nil {
		return nil
	}
	if s.ociManagerPackage != nil || !s.allowOCIFallback.Load() {
		return s.ProbeEngineInventory(ctx)
	}
	if s.engines != nil {
		if inventories := s.engines.List(); len(inventories) > 0 {
			return inventories
		}
	}
	return s.ProbeEngineInventory(ctx)
}
