package runtime

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// computerOCILayers describes each available OCI implementation as an
// execution Layer. Podman, Docker, and Apple Container are runtime engines:
// their stable runtime identity belongs to the Layer, rather than creating a
// Manager record for an implementation Xallet executes through directly.
func computerOCILayers(engines []EngineInventory, observedAt time.Time) []HostRuntimeLayer {
	layers := make([]HostRuntimeLayer, 0, len(engines))
	for _, engine := range engines {
		if !engine.Available {
			continue
		}
		layerID := ociLayerID(engine.EngineID)
		layers = append(layers, HostRuntimeLayer{
			Schema:       "xallet.runtime.layer.v1",
			ID:           layerID,
			Name:         ociEngineName(engine.EngineID) + " OCI Containers",
			Kind:         "oci",
			Version:      strings.TrimSpace(engine.Version),
			RuntimeID:    engine.EngineID,
			Capabilities: uniqueSortedStrings(append([]string{"oci.containers", "runtime.oci", "runtime.oci." + string(engine.EngineID)}, engine.Capabilities...)),
			ObservedAt:   observedAt,
		})
	}
	sort.Slice(layers, func(i, j int) bool { return layers[i].ID < layers[j].ID })
	return layers
}

func ociLayerID(engine EngineID) string { return "layer:oci/" + string(engine) }

func ociEngineName(engine EngineID) string {
	switch engine {
	case EngineDocker:
		return "Docker"
	case EnginePodman:
		return "Podman"
	case EngineAppleContainer:
		return "Apple Container"
	default:
		return string(engine)
	}
}

// ResolveLocalOCIContainerRuntime turns a planner-selected engine into the
// explicit Computer → OCI Layer execution trail for a container Item. The
// engine registry remains an adapter detail; a container is only eligible when
// that adapter is backed by the currently observed Computer graph.
func (c *ControlPlane) ResolveLocalOCIContainerRuntime(engine EngineID) (PocketContainerRuntime, error) {
	if strings.TrimSpace(string(engine)) == "" {
		return PocketContainerRuntime{}, fmt.Errorf("container engine is required")
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return PocketContainerRuntime{}, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return PocketContainerRuntime{}, err
	}
	return resolveOCIContainerRuntime(inventory, engine)
}

func resolveOCIContainerRuntime(inventory HostRuntimeInventory, engine EngineID) (PocketContainerRuntime, error) {
	available := false
	observedAt := inventory.ObservedAt
	for _, candidate := range inventory.Engines {
		if candidate.EngineID != engine {
			continue
		}
		available = candidate.Available
		if candidate.ObservedAt.After(observedAt) {
			observedAt = candidate.ObservedAt
		}
		break
	}
	if !available {
		return PocketContainerRuntime{}, fmt.Errorf("OCI engine %s is not available on this Computer", engine)
	}
	layerID := ociLayerID(engine)
	layerFound := false
	for _, layer := range inventory.Computer.Layers {
		if layer.ID != layerID || layer.Kind != "oci" || layer.RuntimeID != engine || !containsStringValue(layer.Capabilities, "oci.containers") {
			continue
		}
		layerFound = true
		if layer.ObservedAt.After(observedAt) {
			observedAt = layer.ObservedAt
		}
		break
	}
	if !layerFound {
		return PocketContainerRuntime{}, fmt.Errorf("OCI runtime Layer %s is unavailable on this Computer", layerID)
	}
	return PocketContainerRuntime{
		Status:         "ready",
		Message:        "OCI runtime Layer is available",
		ComputerNodeID: inventory.NodeID,
		LayerID:        layerID,
		EngineID:       engine,
		ObservedAt:     observedAt,
	}, nil
}
