package runtime

import (
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
)

// computerVirtualizerManagers observes installed virtualizer control surfaces
// separately from OCI runtime Layers. A product may expose both facets (for example
// Docker Desktop or OrbStack); they retain distinct Manager IDs because one
// creates guest Computers while the other creates Containers.
func computerVirtualizerManagers(observedAt time.Time) ([]HostRuntimeManager, []HostRuntimeLayer, []HostRuntimeRelation) {
	type candidate struct {
		id, name, binary string
	}
	candidates := []candidate{}
	switch runtime.GOOS {
	case "darwin":
		candidates = append(candidates,
			candidate{id: string(HypervisorVirtualization), name: "Apple Virtualization", binary: ""},
			candidate{id: string(HypervisorQEMU), name: "QEMU", binary: "qemu-system-" + runtime.GOARCH},
			candidate{id: string(HypervisorLima), name: "Lima", binary: "limactl"},
			candidate{id: string(HypervisorUTM), name: "UTM", binary: "utmctl"},
			candidate{id: "orbstack", name: "OrbStack", binary: "orb"},
		)
	case "windows":
		candidates = append(candidates, candidate{id: "wsl", name: "WSL", binary: "wsl.exe"})
	default:
		candidates = append(candidates,
			candidate{id: string(HypervisorQEMU), name: "QEMU", binary: "qemu-system-" + runtime.GOARCH},
			candidate{id: string(HypervisorLima), name: "Lima", binary: "limactl"},
		)
	}
	managers := []HostRuntimeManager{}
	layers := []HostRuntimeLayer{}
	relations := []HostRuntimeRelation{}
	for _, candidate := range candidates {
		if candidate.binary != "" {
			if _, err := exec.LookPath(candidate.binary); err != nil {
				continue
			}
		}
		managerID := virtualizerManagerID(candidate.id)
		layerID := virtualizerLayerID(candidate.id)
		capabilities := uniqueSortedStrings([]string{
			"virtualization.manage",
			"virtualization." + candidate.id,
			"computer.guest.create",
			"computer.guest.lifecycle",
			"computer.guest.execute",
		})
		managers = append(managers, HostRuntimeManager{
			Schema: "xallet.runtime.manager.v1", ID: managerID, Name: candidate.name,
			ManagerType: "virtualizer", Capabilities: capabilities, Ownership: "observed", ObservedAt: observedAt,
		})
		layers = append(layers, HostRuntimeLayer{
			Schema: "xallet.runtime.layer.v1", ID: layerID, Name: candidate.name + " Virtualization",
			Kind: "virtualization", SourceKind: "virtualization", ManagerID: managerID,
			Capabilities: uniqueSortedStrings([]string{"virtualization.linux", "virtualization." + candidate.id}), ObservedAt: observedAt,
		})
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: managerID, To: layerID, Kind: "provides",
			Evidence: []string{"manager.probe"}, Confidence: "high", ObservedAt: observedAt,
		})
	}
	sort.Slice(managers, func(i, j int) bool { return managers[i].ID < managers[j].ID })
	sort.Slice(layers, func(i, j int) bool { return layers[i].ID < layers[j].ID })
	sort.Slice(relations, func(i, j int) bool { return relations[i].From < relations[j].From })
	return managers, layers, relations
}

func virtualizerManagerID(id string) string {
	return "manager:virtualizer/" + strings.ToLower(strings.TrimSpace(id))
}

func virtualizerLayerID(id string) string {
	return "layer:virtualization/" + strings.ToLower(strings.TrimSpace(id))
}

func guestComputerID(loadID string) string { return "computer:guest/" + strings.TrimSpace(loadID) }
