package runtime

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/akive/xallet/backend/sdk/virtualizerprobe"
)

// computerVirtualizerPackages is the development fallback for observing
// virtualizers as Organizer Packages. Native discovery and version probing
// stay in the public Virtualizer Probe SDK; this runtime code only projects
// normalized observations into the host graph.
func computerVirtualizerPackages(ctx context.Context, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation) {
	observation := virtualizerprobe.New(virtualizerprobe.Config{}).Observe(ctx)
	packages := make([]HostRuntimePackage, 0, len(observation.Packages))
	for _, observed := range observation.Packages {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		virtualizerID := strings.TrimPrefix(observed.ID, "package:virtualization/")
		capabilities := append([]string(nil), observed.Capabilities...)
		capabilities = append(capabilities, virtualizerProviderCapabilities(virtualizerID)...)
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: []PackageRole{PackageRoleOrganizer}, SourceKind: observed.SourceKind,
			Version: observed.Version, Capabilities: uniqueSortedStrings(capabilities),
			Ownership: "observed", Status: observed.Status, ObservedAt: observedAt,
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return packages, nil
}

func virtualizerProviderCapabilities(id string) []string {
	switch id {
	case string(HypervisorVirtualization):
		return []string{"virtualization.apple", "virtualization.linux", "virtualization.snapshot", "display.native"}
	case string(HypervisorQEMU):
		return []string{"virtualization.qemu", "virtualization.linux", "virtualization.snapshot", "display.vnc"}
	case string(HypervisorLima):
		return []string{"virtualization.lima", "virtualization.linux", "storage.mount"}
	case string(HypervisorUTM):
		return []string{"virtualization.utm", "virtualization.linux", "virtualization.snapshot", "display.vnc"}
	case "orbstack":
		return []string{"virtualization.orbstack", "virtualization.linux", "oci.containers"}
	case "wsl":
		return []string{"virtualization.wsl", "virtualization.linux"}
	default:
		return nil
	}
}

func virtualizerPackageID(id string) string {
	return "package:virtualization/" + strings.ToLower(strings.TrimSpace(id))
}

func guestComputerID(loadID string) string { return "computer:guest/" + strings.TrimSpace(loadID) }
