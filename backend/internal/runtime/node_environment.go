package runtime

import (
	"context"
	"sort"
	"strings"
	"time"

	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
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

// computerBrowserManagers reports browser applications as observed Manager
// Packages. A browser may be installed by another package manager, but its
// runtime role is to manage browser contexts, tabs, and extension capabilities.
func computerBrowserManagers(observedAt time.Time) []HostRuntimePackage {
	observation := browserprobe.New(browserprobe.Config{}).Observe()
	result := make([]HostRuntimePackage, 0, len(observation.Packages))
	for _, observed := range observation.Packages {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		result = append(result, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: []PackageRole{PackageRoleManager}, SourceKind: observed.Kind,
			Capabilities: uniqueSortedStrings(observed.Capabilities), Ownership: "observed", Status: observed.Status,
			ObservedAt: observedAt,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func browserManagerPackageID(browser string) string { return "package:manager/browser/" + browser }

// browserBuilderPackages projects the execution engine bundled inside each
// observed browser application. The browser remains the Manager; its web and
// JavaScript engine is the Builder that can execute browser Workers.
func browserBuilderPackages(packages []HostRuntimePackage, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation) {
	builders := []HostRuntimePackage{}
	relations := []HostRuntimeRelation{}
	for _, manager := range packages {
		if !packageHasRole(manager, PackageRoleManager) || manager.SourceKind != "browser" {
			continue
		}
		browserID := strings.TrimPrefix(manager.ID, "package:manager/browser/")
		engineName, capabilities := browserEngineDefinition(browserID)
		if engineName == "" {
			continue
		}
		builderID := "package:builder/browser-engine/" + browserID
		builders = append(builders, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: builderID, Name: engineName,
			Roles: []PackageRole{PackageRoleBuilder}, SourceKind: "browser-engine",
			Capabilities: capabilities, Ownership: manager.Ownership, Status: manager.Status, ObservedAt: observedAt,
		})
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: manager.ID, To: builderID,
			Kind: packageRelationHosts, Evidence: []string{"application.bundle"}, Confidence: "high", ObservedAt: observedAt,
		})
	}
	sort.Slice(builders, func(i, j int) bool { return builders[i].ID < builders[j].ID })
	return builders, relations
}

func browserEngineDefinition(browserID string) (string, []string) {
	switch browserID {
	case "google-chrome", "chromium", "microsoft-edge", "brave":
		return "Chromium Web Engine", []string{"runtime.chromium", "runtime.javascript", "runtime.v8", "runtime.web"}
	case "firefox":
		return "Gecko Web Engine", []string{"runtime.gecko", "runtime.javascript", "runtime.spidermonkey", "runtime.web"}
	case "safari":
		return "WebKit Web Engine", []string{"runtime.javascript", "runtime.javascriptcore", "runtime.web", "runtime.webkit"}
	default:
		return "", nil
	}
}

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
