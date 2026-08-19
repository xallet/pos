package runtime

import (
	"context"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// discoverComputerToolchainLayers observes locally available language and
// compiler surfaces. It records portable identity, kind, version, and
// capabilities only: executable paths remain local implementation detail.
func discoverComputerToolchainLayers(ctx context.Context, observedAt time.Time) []HostRuntimeLayer {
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
	layers := make([]HostRuntimeLayer, 0, len(candidates))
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
			layers = append(layers, HostRuntimeLayer{
				Schema: "xallet.runtime.layer.v1", ID: toolchainLayerID(candidate.id), Name: candidate.name,
				Kind: candidate.kind, SourceKind: "package", Version: normalizeToolchainVersion(string(output)),
				Capabilities: uniqueSortedStrings(candidate.capabilities), ObservedAt: observedAt,
			})
			break
		}
	}
	sort.Slice(layers, func(i, j int) bool { return layers[i].ID < layers[j].ID })
	return layers
}

func toolchainLayerID(name string) string { return "layer:toolchain/" + name }

func normalizeToolchainVersion(output string) string {
	output = strings.TrimSpace(strings.ReplaceAll(output, "\n", " "))
	if len(output) > 160 {
		output = output[:160]
	}
	return output
}

// linkToolchainLayers relates independently observed installer packages to
// executable Layers. A package is evidence of installation; the Layer proves
// the runtime is usable now.
func linkToolchainLayers(layers []HostRuntimeLayer, packages []HostRuntimePackage, observedAt time.Time) ([]HostRuntimeLayer, []HostRuntimeRelation) {
	byName := map[string]int{}
	for index, layer := range layers {
		byName[strings.TrimPrefix(layer.ID, "layer:toolchain/")] = index
	}
	relations := []HostRuntimeRelation{}
	for _, pkg := range packages {
		name := canonicalToolchainName(pkg.Name)
		index, found := byName[name]
		if !found {
			continue
		}
		if layers[index].ManagerID == "" {
			layers[index].ManagerID = pkg.ManagerID
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: pkg.ID, To: layers[index].ID,
			Kind: "provides", Evidence: []string{"package.inventory", "binary.probe"}, Confidence: "high", ObservedAt: observedAt,
		})
	}
	return layers, relations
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
