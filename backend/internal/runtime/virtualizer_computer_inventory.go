package runtime

import (
	"context"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
)

// computerVirtualizerPackages observes virtualizers as Packages with both
// Organizer and Manager roles: they expose a virtual Computer environment and
// create and supervise that environment.
func computerVirtualizerPackages(ctx context.Context, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation) {
	type candidate struct {
		id, name, binary string
		versionCommand   string
		versionArgs      []string
	}
	candidates := []candidate{}
	switch runtime.GOOS {
	case "darwin":
		candidates = append(candidates,
			candidate{id: string(HypervisorVirtualization), name: "Apple Virtualization", versionCommand: "sw_vers", versionArgs: []string{"-productVersion"}},
			candidate{id: string(HypervisorQEMU), name: "QEMU", binary: "qemu-system-" + runtime.GOARCH, versionArgs: []string{"--version"}},
			candidate{id: string(HypervisorLima), name: "Lima", binary: "limactl", versionArgs: []string{"--version"}},
			candidate{id: string(HypervisorUTM), name: "UTM", binary: "utmctl", versionArgs: []string{"--version"}},
			candidate{id: "orbstack", name: "OrbStack", binary: "orb", versionArgs: []string{"version"}},
		)
	case "windows":
		candidates = append(candidates, candidate{id: "wsl", name: "WSL", binary: "wsl.exe", versionArgs: []string{"--version"}})
	default:
		candidates = append(candidates,
			candidate{id: string(HypervisorQEMU), name: "QEMU", binary: "qemu-system-" + runtime.GOARCH, versionArgs: []string{"--version"}},
			candidate{id: string(HypervisorLima), name: "Lima", binary: "limactl", versionArgs: []string{"--version"}},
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
		capabilities = uniqueSortedStrings(append(capabilities, virtualizerProviderCapabilities(candidate.id)...))
		versionCommand := candidate.versionCommand
		if versionCommand == "" {
			versionCommand = candidate.binary
		}
		version := probeVirtualizerVersion(ctx, versionCommand, candidate.versionArgs)
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: packageID, Name: candidate.name,
			Roles: []PackageRole{PackageRoleOrganizer, PackageRoleManager}, SourceKind: "virtualization",
			Version: version, Capabilities: capabilities, Ownership: "observed", Status: "available", ObservedAt: observedAt,
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(relations, func(i, j int) bool { return relations[i].From < relations[j].From })
	return packages, relations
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

func probeVirtualizerVersion(ctx context.Context, command string, args []string) string {
	if strings.TrimSpace(command) == "" {
		return ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(probeCtx, command, args...).CombinedOutput()
	if err != nil {
		return ""
	}
	return normalizeToolchainVersion(string(output))
}

func virtualizerPackageID(id string) string {
	return "package:virtualization/" + strings.ToLower(strings.TrimSpace(id))
}

func guestComputerID(loadID string) string { return "computer:guest/" + strings.TrimSpace(loadID) }
