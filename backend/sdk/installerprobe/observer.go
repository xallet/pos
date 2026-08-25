// Package installerprobe contains the native probing mechanics shared by the
// Installer Manager Package and xalletd's development fallback.
package installerprobe

import (
	"bufio"
	"context"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

// Candidate describes one locally discoverable installer Manager.
type Candidate struct {
	ID           string
	Name         string
	Binary       string
	Capabilities []string
	ListArgs     []string
	ListFormat   string
}

// CommandRunner is the process boundary needed by the probe.
type CommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, binary, args...).CombinedOutput()
}

type Config struct {
	Candidates []Candidate
	LookPath   func(string) (string, error)
	Runner     CommandRunner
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
		config.Runner = ExecCommandRunner{}
	}
	return Probe{config: config}
}

// DefaultCandidates returns the installer Managers that can be observed on
// the current operating system. Candidates without a list command still
// contribute an available Manager Package when their executable is present.
func DefaultCandidates() []Candidate {
	installerCapabilities := func(listArgs []string) []string {
		capabilities := []string{"package.install"}
		if len(listArgs) > 0 {
			capabilities = append(capabilities, "package.list")
		}
		return capabilities
	}
	switch runtime.GOOS {
	case "darwin":
		return []Candidate{
			{ID: "homebrew", Name: "Homebrew", Binary: "brew", Capabilities: installerCapabilities([]string{"list", "--versions"}), ListArgs: []string{"list", "--versions"}, ListFormat: "whitespace"},
			{ID: "macports", Name: "MacPorts", Binary: "port", Capabilities: installerCapabilities([]string{"installed"}), ListArgs: []string{"installed"}, ListFormat: "port"},
		}
	case "windows":
		return []Candidate{
			{ID: "chocolatey", Name: "Chocolatey", Binary: "choco", Capabilities: installerCapabilities([]string{"list", "--local-only", "--limit-output"}), ListArgs: []string{"list", "--local-only", "--limit-output"}, ListFormat: "pipe"},
			{ID: "winget", Name: "WinGet", Binary: "winget", Capabilities: installerCapabilities([]string{"list", "--accept-source-agreements"}), ListArgs: []string{"list", "--accept-source-agreements"}, ListFormat: "table"},
			{ID: "scoop", Name: "Scoop", Binary: "scoop", Capabilities: installerCapabilities([]string{"list"}), ListArgs: []string{"list"}, ListFormat: "table"},
		}
	default:
		return []Candidate{
			{ID: "apt", Name: "APT", Binary: "apt-get", Capabilities: installerCapabilities([]string{"list", "--installed"}), ListArgs: []string{"list", "--installed"}, ListFormat: "apt"},
			{ID: "dnf", Name: "DNF", Binary: "dnf", Capabilities: installerCapabilities([]string{"list", "installed"}), ListArgs: []string{"list", "installed"}, ListFormat: "whitespace"},
			{ID: "pacman", Name: "Pacman", Binary: "pacman", Capabilities: installerCapabilities([]string{"-Q"}), ListArgs: []string{"-Q"}, ListFormat: "whitespace"},
			{ID: "snap", Name: "Snap", Binary: "snap", Capabilities: installerCapabilities([]string{"list"}), ListArgs: []string{"list"}, ListFormat: "table"},
			{ID: "flatpak", Name: "Flatpak", Binary: "flatpak", Capabilities: installerCapabilities([]string{"list", "--app", "--columns=application,version"}), ListArgs: []string{"list", "--app", "--columns=application,version"}, ListFormat: "whitespace"},
			{ID: "nix", Name: "Nix", Binary: "nix", Capabilities: installerCapabilities([]string{"profile", "list", "--json"}), ListArgs: []string{"profile", "list", "--json"}, ListFormat: "nix-json"},
			{ID: "apk", Name: "Alpine APK", Binary: "apk", Capabilities: installerCapabilities([]string{"info", "-v"}), ListArgs: []string{"info", "-v"}, ListFormat: "apk"},
		}
	}
}

// Observe probes configured installer Managers and returns only normalized
// Package, installation, and relationship facts.
func (p Probe) Observe(ctx context.Context) pluginprotocol.Observation {
	if ctx == nil {
		ctx = context.Background()
	}
	packages := make([]pluginprotocol.PackageObservation, 0, len(p.config.Candidates))
	installations := []pluginprotocol.InstallationObservation{}
	relations := []pluginprotocol.PackageRelationObservation{}
	for _, candidate := range p.config.Candidates {
		if strings.TrimSpace(candidate.ID) == "" || strings.TrimSpace(candidate.Binary) == "" {
			continue
		}
		if _, err := p.config.LookPath(candidate.Binary); err != nil {
			continue
		}
		version := p.firstLine(ctx, candidate.Binary, "--version")
		managerID := "package:manager/" + strings.ToLower(strings.TrimSpace(candidate.ID))
		packages = append(packages, pluginprotocol.PackageObservation{
			ID: managerID, Name: candidate.Name, Kind: "installer", Version: version,
			Status: "available", Health: "available", Ready: true, Capabilities: uniqueStrings(candidate.Capabilities), ObservedAt: time.Now().UTC(),
		})
		if len(candidate.ListArgs) == 0 {
			continue
		}
		output, err := p.run(ctx, candidate.Binary, candidate.ListArgs...)
		if err != nil {
			continue
		}
		if candidate.ListFormat == "nix-json" {
			for _, entry := range parseNixProfileEntries(output) {
				installations = append(installations, pluginprotocol.InstallationObservation{
					ID:        "package:" + strings.ToLower(strings.TrimSpace(candidate.ID)) + "/" + safeID(entry.Name),
					PackageID: managerID, Name: entry.Name, Version: entry.Version, Status: "installed", ObservedAt: time.Now().UTC(),
				})
				relations = append(relations, pluginprotocol.PackageRelationObservation{
					From: managerID, To: "package:" + strings.ToLower(strings.TrimSpace(candidate.ID)) + "/" + safeID(entry.Name), Kind: "provides",
					Evidence: []string{"manager.list"}, Confidence: "high", ObservedAt: time.Now().UTC(),
				})
			}
			continue
		}
		for _, installation := range parseInstallations(candidate, output, managerID) {
			installations = append(installations, installation)
			relations = append(relations, pluginprotocol.PackageRelationObservation{
				From: managerID, To: installation.ID, Kind: "provides",
				Evidence: []string{"manager.list"}, Confidence: "high", ObservedAt: time.Now().UTC(),
			})
		}
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(installations, func(i, j int) bool { return installations[i].ID < installations[j].ID })
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].From == relations[j].From {
			return relations[i].To < relations[j].To
		}
		return relations[i].From < relations[j].From
	})
	return pluginprotocol.Observation{
		ResourceCount: len(packages), ReadyCount: len(packages), Packages: packages,
		Installations: installations, Relations: relations,
	}
}

func (p Probe) firstLine(ctx context.Context, binary string, args ...string) string {
	output, err := p.run(ctx, binary, args...)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(output), "\n") {
		if value := normalizeField(line); value != "" {
			return value
		}
	}
	return ""
}

func (p Probe) run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return p.config.Runner.Run(ctx, binary, args...)
}

func parseInstallations(candidate Candidate, output []byte, managerID string) []pluginprotocol.InstallationObservation {
	installations := []pluginprotocol.InstallationObservation{}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var name, version string
		if candidate.ListFormat == "pipe" {
			parts := strings.Split(line, "|")
			if len(parts) >= 2 {
				name, version = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			}
		} else {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				name, version = parts[0], parts[1]
			}
		}
		name = normalizeField(name)
		version = normalizeField(version)
		if name == "" || version == "" {
			continue
		}
		installationID := "package:" + strings.ToLower(strings.TrimSpace(candidate.ID)) + "/" + safeID(name)
		installations = append(installations, pluginprotocol.InstallationObservation{
			ID: installationID, PackageID: managerID, Name: name, Version: version, Status: "installed", ObservedAt: time.Now().UTC(),
		})
	}
	return installations
}

func normalizeField(value string) string {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r", ""))
	if len(value) > 160 {
		value = value[:160]
	}
	return value
}

func safeID(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var builder strings.Builder
	for _, character := range value {
		switch {
		case character >= 'a' && character <= 'z', character >= '0' && character <= '9', character == '-', character == '.', character == '_':
			builder.WriteRune(character)
		case character == ' ' || character == '/':
			builder.WriteByte('-')
		}
	}
	return builder.String()
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
