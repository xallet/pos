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
	if len(config.Candidates) == 0 {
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
		{ID: "ruby", Name: "Ruby", Kind: "interpreter", Commands: []string{"ruby"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.ruby"}},
		{ID: "java", Name: "Java", Kind: "runtime", Commands: []string{"java"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.java"}},
		{ID: "go", Name: "Go", Kind: "toolchain", Commands: []string{"go"}, VersionArgs: []string{"version"}, Capabilities: []string{"runtime.go", "build.go"}},
		{ID: "gcc", Name: "GCC", Kind: "compiler", Commands: []string{"gcc"}, VersionArgs: []string{"--version"}, Capabilities: []string{"build.c", "build.cpp"}},
		{ID: "clang", Name: "Clang", Kind: "compiler", Commands: []string{"clang"}, VersionArgs: []string{"--version"}, Capabilities: []string{"build.c", "build.cpp", "build.objective-c"}},
		{ID: "rust", Name: "Rust", Kind: "toolchain", Commands: []string{"rustc"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.rust", "build.rust"}},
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
		ID: packageID, Name: candidate.Name, Kind: candidate.Kind, Version: normalizeVersion(output),
		Status: "ready", Health: "healthy", Ready: true, Capabilities: capabilities,
		ObservedAt: time.Now().UTC(),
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
