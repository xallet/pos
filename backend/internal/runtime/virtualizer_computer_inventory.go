package runtime

import (
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
)

// computerVirtualizerPackages observes virtualizers as Packages with both
// Organizer and Manager roles: they expose a virtual Computer environment and
// create and supervise that environment.
func computerVirtualizerPackages(observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation) {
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
	packages := []HostRuntimePackage{}
	relations := []HostRuntimeRelation{}
	for _, candidate := range candidates {
		if candidate.binary != "" {
			if _, err := exec.LookPath(candidate.binary); err != nil {
				continue
			}
		}
		packageID := virtualizerPackageID(candidate.id)
		capabilities := uniqueSortedStrings([]string{
			"virtualization.manage",
			"virtualization." + candidate.id,
			"computer.guest.create",
			"computer.guest.lifecycle",
			"computer.guest.execute",
		})
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: packageID, Name: candidate.name,
			Roles: []PackageRole{PackageRoleOrganizer, PackageRoleManager}, SourceKind: "virtualization",
			ManagerID: packageID, ManagerType: "virtualizer", Kind: "virtualizer",
			Capabilities: uniqueSortedStrings(append(capabilities, "virtualization.linux")), Ownership: "observed", Status: "available", ObservedAt: observedAt,
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(relations, func(i, j int) bool { return relations[i].From < relations[j].From })
	return packages, relations
}

// computerVirtualizerManagers is the transitional adapter for the older
// inventory assembly path. The normalized source is one role-bearing Package.
func computerVirtualizerManagers(observedAt time.Time) ([]HostRuntimeManager, []HostRuntimePackage, []HostRuntimeRelation) {
	packages, relations := computerVirtualizerPackages(observedAt)
	return append([]HostRuntimeManager(nil), packages...), packages, relations
}

func virtualizerPackageID(id string) string {
	return "package:virtualization/" + strings.ToLower(strings.TrimSpace(id))
}

func virtualizerManagerID(id string) string { return virtualizerPackageID(id) }

func guestComputerID(loadID string) string { return "computer:guest/" + strings.TrimSpace(loadID) }
