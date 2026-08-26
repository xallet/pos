// Package toolchainprobe contains native Builder Package probing mechanics.
package toolchainprobe

import (
	"context"
	"os/exec"
	"sort"
	"strings"
	"time"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// VersionRunner is the process boundary needed by the probe.
type VersionRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type ExecVersionRunner struct{}

func (ExecVersionRunner) Run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, binary, args...).CombinedOutput()
}

type Config struct {
	Candidates []builderprotocol.Candidate
	LookPath   func(string) (string, error)
	Runner     VersionRunner
}

type Probe struct {
	config Config
}

func New(config Config) Probe {
	return newProbe(config, true)
}

// NewWithCandidates constructs a probe using exactly the candidates supplied
// by the caller. It is used by scoped Builder Packages so an empty declaration
// cannot silently bundle every default toolchain family.
func NewWithCandidates(config Config) Probe {
	return newProbe(config, false)
}

func newProbe(config Config, useDefaults bool) Probe {
	if useDefaults && len(config.Candidates) == 0 {
		config.Candidates = DefaultCandidates()
	}
	if config.LookPath == nil {
		config.LookPath = exec.LookPath
	}
	if config.Runner == nil {
		config.Runner = ExecVersionRunner{}
	}
	return Probe{config: config}
}

func DefaultCandidates() []builderprotocol.Candidate {
	return []builderprotocol.Candidate{
		{ID: "python", Name: "Python", Kind: "interpreter", Commands: []string{"python3", "python"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.python"}},
		{ID: "php", Name: "PHP", Kind: "interpreter", Commands: []string{"php"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.php"}},
		{ID: "perl", Name: "Perl", Kind: "interpreter", Commands: []string{"perl"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.perl"}},
		{ID: "node", Name: "Node.js", Kind: "interpreter", Commands: []string{"node"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.node"}},
		{ID: "bun", Name: "Bun", Kind: "runtime", Commands: []string{"bun"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.bun", "runtime.javascript"}},
		{ID: "deno", Name: "Deno", Kind: "runtime", Commands: []string{"deno"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.deno", "runtime.javascript"}},
		{ID: "ruby", Name: "Ruby", Kind: "interpreter", Commands: []string{"ruby"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.ruby"}},
		{ID: "java", Name: "Java", Kind: "runtime", Commands: []string{"java"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.java"}},
		{ID: "dotnet", Name: ".NET", Kind: "runtime", Commands: []string{"dotnet"}, VersionArgs: []string{"--version"}, Capabilities: []string{"build.dotnet", "runtime.dotnet"}},
		{ID: "lua", Name: "Lua", Kind: "interpreter", Commands: []string{"lua"}, VersionArgs: []string{"-v"}, Capabilities: []string{"runtime.lua"}},
		{ID: "go", Name: "Go", Kind: "toolchain", Commands: []string{"go"}, VersionArgs: []string{"version"}, Capabilities: []string{"runtime.go", "build.go"}},
		{ID: "gcc", Name: "GCC", Kind: "compiler", Commands: []string{"gcc"}, VersionArgs: []string{"--version"}, Capabilities: []string{"build.c", "build.cpp"}},
		{ID: "clang", Name: "Clang", Kind: "compiler", Commands: []string{"clang"}, VersionArgs: []string{"--version"}, Capabilities: []string{"build.c", "build.cpp", "build.objective-c"}},
		{ID: "javac", Name: "Java Compiler", Kind: "compiler", Commands: []string{"javac"}, VersionArgs: []string{"--version"}, Capabilities: []string{"build.java"}},
		{ID: "kotlinc", Name: "Kotlin", Kind: "toolchain", Commands: []string{"kotlinc"}, VersionArgs: []string{"-version"}, Capabilities: []string{"build.kotlin", "runtime.kotlin"}},
		{ID: "rust", Name: "Rust", Kind: "toolchain", Commands: []string{"rustc"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.rust", "build.rust"}},
		{ID: "swift", Name: "Swift", Kind: "toolchain", Commands: []string{"swift"}, VersionArgs: []string{"--version"}, Capabilities: []string{"build.swift", "runtime.swift"}},
		{ID: "zig", Name: "Zig", Kind: "compiler", Commands: []string{"zig"}, VersionArgs: []string{"version"}, Capabilities: []string{"build.zig"}},
	}
}

// Observe probes each candidate until one command is usable and returns only
// normalized Builder Package facts. Local executable paths and raw output do
// not leave the probe.
func (p Probe) Observe(ctx context.Context) []pluginprotocol.PackageObservation {
	if ctx == nil {
		ctx = context.Background()
	}
	packages := make([]pluginprotocol.PackageObservation, 0, len(p.config.Candidates))
	for _, candidate := range p.config.Candidates {
		if strings.TrimSpace(candidate.ID) == "" {
			continue
		}
		for _, command := range candidate.Commands {
			if _, err := p.config.LookPath(command); err != nil {
				continue
			}
			probeContext, cancel := context.WithTimeout(ctx, 2*time.Second)
			output, err := p.config.Runner.Run(probeContext, command, candidate.VersionArgs...)
			cancel()
			if err != nil {
				continue
			}
			packages = append(packages, normalizedPackage(candidate, output))
			break
		}
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return packages
}

func normalizedPackage(candidate builderprotocol.Candidate, output []byte) pluginprotocol.PackageObservation {
	capabilities := append([]string(nil), candidate.Capabilities...)
	sort.Strings(capabilities)
	packageID := strings.TrimSpace(candidate.PackageID)
	if packageID == "" {
		packageID = "package:toolchain/" + strings.ToLower(strings.TrimSpace(candidate.ID))
	}
	return pluginprotocol.PackageObservation{
		ID: packageID, Name: candidate.Name, Kind: candidate.Kind, SourceKind: candidate.Kind,
		Roles: []string{"builder"}, Version: normalizeVersion(output), Status: "ready", Health: "healthy", Ready: true,
		Capabilities: capabilities,
		ObservedAt:   time.Now().UTC(),
	}
}

func normalizeVersion(output []byte) string {
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > 160 {
			return line[:160]
		}
		return line
	}
	return ""
}
