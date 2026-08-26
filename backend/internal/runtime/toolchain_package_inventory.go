package runtime

import (
	"context"
	"sort"
	"strings"
	"time"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/toolchainprobe"
)

// discoverComputerToolchainPackages observes locally available language and
// compiler surfaces. It records portable identity, kind, version, and
// capabilities only: executable paths remain local implementation detail.
func discoverComputerToolchainPackages(ctx context.Context, observedAt time.Time) []HostRuntimePackage {
	return runtimeToolchainPackages(observeToolchainCandidates(ctx, nil), observedAt)
}

// discoverServiceBuilderPackages is the development-only fallback for
// service-declared Builder candidates. In a composed runtime the selected
// Builder Package receives the same candidates through xallet.builder.v1.
func discoverServiceBuilderPackages(ctx context.Context, candidates []builderprotocol.Candidate, observedAt time.Time) []HostRuntimePackage {
	return runtimeToolchainPackages(observeToolchainCandidates(ctx, candidates), observedAt)
}

func toolchainPackageID(name string) string { return "package:toolchain/" + name }

func normalizeToolchainVersion(output string) string {
	output = strings.TrimSpace(strings.ReplaceAll(output, "\n", " "))
	if len(output) > 160 {
		output = output[:160]
	}
	return output
}

func observeToolchainCandidates(ctx context.Context, candidates []builderprotocol.Candidate) []pluginprotocol.PackageObservation {
	if ctx == nil {
		ctx = context.Background()
	}
	probeContext, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	config := toolchainprobe.Config{Candidates: candidates}
	return toolchainprobe.New(config).Observe(probeContext)
}

func runtimeToolchainPackages(observations []pluginprotocol.PackageObservation, observedAt time.Time) []HostRuntimePackage {
	packages := make([]HostRuntimePackage, 0, len(observations))
	for _, observed := range observations {
		if strings.TrimSpace(observed.ID) == "" {
			continue
		}
		packages = append(packages, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: observed.ID, Name: observed.Name,
			Roles: observedPackageRoles(observed.Roles, PackageRoleBuilder), SourceKind: firstNonEmpty(observed.SourceKind, observed.Kind), Version: observed.Version,
			Capabilities: uniqueSortedStrings(observed.Capabilities), Status: "available", ObservedAt: observedAt,
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return packages
}

// linkToolchainPackages relates independently observed installer packages to
// executable Builder Packages. An installation is evidence of installation;
// the Package proves that the runtime is usable now.
func linkToolchainPackages(packages []HostRuntimePackage, installations []HostRuntimeInstallation, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation) {
	byName := map[string]int{}
	for index, pkg := range packages {
		byName[strings.TrimPrefix(pkg.ID, "package:toolchain/")] = index
	}
	relations := []HostRuntimeRelation{}
	for _, installation := range installations {
		name := canonicalToolchainName(installation.Name)
		index, found := byName[name]
		if !found {
			continue
		}
		if packages[index].InstalledBy == "" {
			packages[index].InstalledBy = installation.PackageID
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: installation.ID, To: packages[index].ID,
			Kind: "provides", Evidence: []string{"package.inventory", "binary.probe"}, Confidence: "high", ObservedAt: observedAt,
		})
	}
	return packages, relations
}

func canonicalToolchainName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if index := strings.IndexByte(value, '@'); index > 0 {
		value = value[:index]
	}
	switch value {
	case "python3", "python":
		return "python"
	case "nodejs", "node":
		return "node"
	case "golang", "go":
		return "go"
	case "rustc", "rust":
		return "rust"
	default:
		return value
	}
}
