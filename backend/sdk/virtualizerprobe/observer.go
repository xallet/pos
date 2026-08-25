// Package virtualizerprobe contains native virtualizer discovery mechanics
// shared by the Virtualizer Observer Organizer Package and xalletd's fallback.
package virtualizerprobe

import (
	"context"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type Candidate struct {
	ID           string
	Name         string
	Binary       string
	VersionArgs  []string
	Capabilities []string
}

type VersionRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type ExecVersionRunner struct{}

func (ExecVersionRunner) Run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, binary, args...).CombinedOutput()
}

type Config struct {
	Candidates []Candidate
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

func DefaultCandidates() []Candidate {
	guestCapabilities := func(id string, extras ...string) []string {
		return append([]string{
			"virtualization." + id,
			"computer.guest.create", "computer.guest.lifecycle", "computer.guest.execute",
		}, extras...)
	}
	switch runtime.GOOS {
	case "darwin":
		return []Candidate{
			{ID: "vz", Name: "Apple Virtualization", Binary: "sw_vers", VersionArgs: []string{"-productVersion"}, Capabilities: guestCapabilities("apple", "virtualization.apple", "virtualization.linux", "virtualization.snapshot", "display.native")},
			{ID: "qemu", Name: "QEMU", Binary: "qemu-system-" + runtime.GOARCH, VersionArgs: []string{"--version"}, Capabilities: guestCapabilities("qemu", "virtualization.qemu", "virtualization.linux", "virtualization.snapshot", "display.vnc")},
			{ID: "lima", Name: "Lima", Binary: "limactl", VersionArgs: []string{"--version"}, Capabilities: guestCapabilities("lima", "virtualization.lima", "virtualization.linux", "storage.mount")},
			{ID: "utm", Name: "UTM", Binary: "utmctl", VersionArgs: []string{"--version"}, Capabilities: guestCapabilities("utm", "virtualization.utm", "virtualization.linux", "virtualization.snapshot", "display.vnc")},
			{ID: "orbstack", Name: "OrbStack", Binary: "orb", VersionArgs: []string{"version"}, Capabilities: guestCapabilities("orbstack", "virtualization.orbstack", "virtualization.linux", "oci.containers")},
		}
	case "windows":
		return []Candidate{{ID: "wsl", Name: "WSL", Binary: "wsl.exe", VersionArgs: []string{"--version"}, Capabilities: guestCapabilities("wsl", "virtualization.wsl", "virtualization.linux")}}
	default:
		return []Candidate{
			{ID: "qemu", Name: "QEMU", Binary: "qemu-system-" + runtime.GOARCH, VersionArgs: []string{"--version"}, Capabilities: guestCapabilities("qemu", "virtualization.qemu", "virtualization.linux", "virtualization.snapshot", "display.vnc")},
			{ID: "lima", Name: "Lima", Binary: "limactl", VersionArgs: []string{"--version"}, Capabilities: guestCapabilities("lima", "virtualization.lima", "virtualization.linux", "storage.mount")},
		}
	}
}

func (p Probe) Observe(ctx context.Context) pluginprotocol.Observation {
	if ctx == nil {
		ctx = context.Background()
	}
	packages := make([]pluginprotocol.PackageObservation, 0, len(p.config.Candidates))
	for _, candidate := range p.config.Candidates {
		if strings.TrimSpace(candidate.ID) == "" || strings.TrimSpace(candidate.Binary) == "" {
			continue
		}
		if _, err := p.config.LookPath(candidate.Binary); err != nil {
			continue
		}
		probeContext, cancel := context.WithTimeout(ctx, 2*time.Second)
		output, err := p.config.Runner.Run(probeContext, candidate.Binary, candidate.VersionArgs...)
		cancel()
		if err != nil {
			continue
		}
		packages = append(packages, pluginprotocol.PackageObservation{
			ID: "package:virtualization/" + strings.ToLower(strings.TrimSpace(candidate.ID)), Name: candidate.Name,
			Kind: "virtualizer", SourceKind: "virtualization", Roles: []string{"organizer"},
			Version: normalizeVersion(output), Status: "available", Health: "available", Ready: true,
			Capabilities: uniqueStrings(candidate.Capabilities),
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return pluginprotocol.Observation{ResourceCount: len(packages), ReadyCount: len(packages), Packages: packages}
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

func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
