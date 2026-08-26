package runtime

import (
	"context"
	"sort"
	"strings"
	"time"

	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/browserprobe"
	"github.com/akive/xallet/backend/sdk/computerprobe"
)

const computerSchema = "xallet.computer.v1"

// probeComputer returns placement-relevant local facts without
// exporting device identifiers, paths, interfaces, addresses, profiles, or
// credentials into Xallet state.
func probeComputer(observedAt time.Time) Computer {
	response, err := computerprobe.New(computerprobe.Config{ObservedAt: func() time.Time { return observedAt }}).Observe(context.Background(), computerprotocol.NewRequest("computer-environment-fallback"))
	if err != nil {
		return Computer{Schema: computerSchema, ObservedAt: observedAt}
	}
	return Computer{
		Schema: response.Schema, Platform: response.Platform, Architecture: response.Architecture,
		Runtime: response.Runtime, CPUCount: response.CPUCount, CPUCapacity: response.CPUCapacity,
		MemoryCapacityBytes: response.MemoryCapacityBytes, Containerized: response.Containerized,
		Network:    ComputerNetwork{InterfaceCount: response.Network.InterfaceCount, Online: response.Network.Online, PrivateNetwork: response.Network.PrivateNetwork},
		ObservedAt: response.ObservedAt,
	}
}

func linuxCPUCapacity(readFile func(string) ([]byte, error), hostCPUCapacity float64) float64 {
	return computerprobe.LinuxCPUCapacity(readFile, hostCPUCapacity)
}

func linuxMemoryCapacityBytes(readFile func(string) ([]byte, error)) uint64 {
	return computerprobe.LinuxMemoryCapacityBytes(readFile)
}

func parseMemoryCapacityBytes(value string, multiplier uint64) uint64 {
	return computerprobe.ParseMemoryCapacityBytes(value, multiplier)
}

// computerBrowserPackages translates the shared browser observation into
// Manager and Builder Packages. A browser may be installed by another package
// manager, but its runtime role is to manage browser contexts, tabs, and
// extension capabilities; its bundled web engine is a Builder.
func computerBrowserPackages(observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation) {
	return browserPackagesFromObservation(browserprobe.New(browserprobe.Config{}).Observe(), observedAt)
}

func browserPackagesFromObservation(observation pluginprotocol.Observation, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation) {
	result := make([]HostRuntimePackage, 0, len(observation.Packages))
	for _, observed := range observation.Packages {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		result = append(result, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: browserObservedPackageRoles(observed), SourceKind: firstNonEmpty(observed.SourceKind, observed.Kind),
			Version:      observed.Version,
			Capabilities: uniqueSortedStrings(observed.Capabilities), Ownership: "observed", Status: observed.Status,
			ObservedAt: observedAt,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	relations := make([]HostRuntimeRelation, 0, len(observation.Relations))
	for _, observed := range observation.Relations {
		if strings.TrimSpace(observed.From) == "" || strings.TrimSpace(observed.To) == "" || strings.TrimSpace(observed.Kind) == "" {
			continue
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: observed.From, To: observed.To,
			Kind: observed.Kind, Evidence: append([]string(nil), observed.Evidence...),
			Confidence: observed.Confidence, ObservedAt: observedAt,
		})
	}
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].From == relations[j].From {
			return relations[i].To < relations[j].To
		}
		return relations[i].From < relations[j].From
	})
	return result, relations
}

func browserObservedPackageRoles(observed pluginprotocol.PackageObservation) []PackageRole {
	defaultRole := PackageRoleManager
	if strings.EqualFold(strings.TrimSpace(firstNonEmpty(observed.SourceKind, observed.Kind)), "browser-engine") {
		defaultRole = PackageRoleBuilder
	}
	return observedPackageRoles(observed.Roles, defaultRole)
}

func browserManagerPackageID(browser string) string { return "package:manager/browser/" + browser }

// browserManagerPackageRelations links an installer-observed package to the
// app Manager it provides. The relation is emitted only when both sides were
// independently observed, so it never guesses that a package manager owns a
// browser merely because that browser happens to be installed.
func browserManagerPackageRelations(managers []HostRuntimePackage, installations []HostRuntimeInstallation, observedAt time.Time) []HostRuntimeRelation {
	browsers := map[string]bool{}
	for _, manager := range managers {
		if packageHasRole(manager, PackageRoleManager) && manager.SourceKind == "browser" {
			browsers[manager.ID] = true
		}
	}
	relations := []HostRuntimeRelation{}
	for _, pkg := range installations {
		candidate := browserManagerPackageID(normalizeBrowserContextBrowser(pkg.Name))
		if !browsers[candidate] {
			continue
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: pkg.ID, To: candidate,
			Kind: packageRelationProvides, Evidence: []string{"package.inventory"}, Confidence: "high", ObservedAt: observedAt,
		})
	}
	return relations
}
