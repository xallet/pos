package runtime

import (
	"context"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// discoverComputerToolchainPackages observes locally available language and
// compiler surfaces. It records portable identity, kind, version, and
// capabilities only: executable paths remain local implementation detail.
func discoverComputerToolchainPackages(ctx context.Context, observedAt time.Time) []HostRuntimePackage {
	type candidate struct {
		id           string
		name         string
		kind         string
		commands     []string
		versionArgs  []string
		capabilities []string
	}
	candidates := []candidate{
		{id: "python", name: "Python", kind: "interpreter", commands: []string{"python3", "python"}, versionArgs: []string{"--version"}, capabilities: []string{"runtime.python"}},
		{id: "php", name: "PHP", kind: "interpreter", commands: []string{"php"}, versionArgs: []string{"--version"}, capabilities: []string{"runtime.php"}},
		{id: "perl", name: "Perl", kind: "interpreter", commands: []string{"perl"}, versionArgs: []string{"--version"}, capabilities: []string{"runtime.perl"}},
		{id: "node", name: "Node.js", kind: "interpreter", commands: []string{"node"}, versionArgs: []string{"--version"}, capabilities: []string{"runtime.node"}},
		{id: "ruby", name: "Ruby", kind: "interpreter", commands: []string{"ruby"}, versionArgs: []string{"--version"}, capabilities: []string{"runtime.ruby"}},
		{id: "java", name: "Java", kind: "runtime", commands: []string{"java"}, versionArgs: []string{"--version"}, capabilities: []string{"runtime.java"}},
		{id: "go", name: "Go", kind: "toolchain", commands: []string{"go"}, versionArgs: []string{"version"}, capabilities: []string{"runtime.go", "build.go"}},
		{id: "gcc", name: "GCC", kind: "compiler", commands: []string{"gcc"}, versionArgs: []string{"--version"}, capabilities: []string{"build.c", "build.cpp"}},
		{id: "clang", name: "Clang", kind: "compiler", commands: []string{"clang"}, versionArgs: []string{"--version"}, capabilities: []string{"build.c", "build.cpp", "build.objective-c"}},
		{id: "rust", name: "Rust", kind: "toolchain", commands: []string{"rustc"}, versionArgs: []string{"--version"}, capabilities: []string{"runtime.rust", "build.rust"}},
	}
	packages := make([]HostRuntimePackage, 0, len(candidates))
	for _, candidate := range candidates {
		for _, command := range candidate.commands {
			if _, err := exec.LookPath(command); err != nil {
				continue
			}
			probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
			output, err := exec.CommandContext(probeCtx, command, candidate.versionArgs...).CombinedOutput()
			cancel()
			if err != nil {
				continue
			}
			packages = append(packages, HostRuntimePackage{
				Schema: "xallet.runtime.package.v1", ID: toolchainPackageID(candidate.id), Name: candidate.name,
				Roles: []PackageRole{PackageRoleBuilder}, SourceKind: candidate.kind, Version: normalizeToolchainVersion(string(output)),
				Capabilities: uniqueSortedStrings(candidate.capabilities), ObservedAt: observedAt,
			})
			break
		}
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return packages
}

func toolchainPackageID(name string) string { return "package:toolchain/" + name }

func normalizeToolchainVersion(output string) string {
	output = strings.TrimSpace(strings.ReplaceAll(output, "\n", " "))
	if len(output) > 160 {
		output = output[:160]
	}
	return output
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
			packages[index].InstalledBy = installation.ManagerID
			if packages[index].InstalledBy == "" {
				packages[index].InstalledBy = installation.PackageID
			}
		}
		if packages[index].ManagerID == "" {
			packages[index].ManagerID = installation.ManagerID
			if packages[index].ManagerID == "" {
				packages[index].ManagerID = installation.PackageID
			}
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
