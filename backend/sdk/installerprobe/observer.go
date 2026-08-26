// Package installerprobe contains the native probing mechanics shared by the
// Installer Manager Package and xalletd's development fallback.
package installerprobe

import (
	"bufio"
	"context"
	"encoding/json"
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
	Kind         string
	Binary       string
	Binaries     []string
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
	languageManagers := []Candidate{
		{ID: "npm", Name: "npm", Kind: "package-manager", Binary: "npm", Capabilities: installerCapabilities([]string{"list", "--global", "--depth=0", "--json"}), ListArgs: []string{"list", "--global", "--depth=0", "--json"}, ListFormat: "npm-json"},
		{ID: "pnpm", Name: "pnpm", Kind: "package-manager", Binary: "pnpm", Capabilities: installerCapabilities([]string{"list", "--global", "--depth=0", "--json"}), ListArgs: []string{"list", "--global", "--depth=0", "--json"}, ListFormat: "npm-json"},
		{ID: "yarn", Name: "Yarn", Kind: "package-manager", Binary: "yarn", Capabilities: installerCapabilities([]string{"global", "list", "--json"}), ListArgs: []string{"global", "list", "--json"}, ListFormat: "yarn-json"},
		{ID: "pip", Name: "pip", Kind: "package-manager", Binary: "pip3", Binaries: []string{"pip"}, Capabilities: installerCapabilities([]string{"list", "--format=json"}), ListArgs: []string{"list", "--format=json"}, ListFormat: "pip-json"},
		{ID: "cargo", Name: "Cargo", Kind: "package-manager", Binary: "cargo", Capabilities: installerCapabilities([]string{"install", "--list"}), ListArgs: []string{"install", "--list"}, ListFormat: "cargo"},
		{ID: "gem", Name: "RubyGems", Kind: "package-manager", Binary: "gem", Capabilities: installerCapabilities([]string{"list", "--local"}), ListArgs: []string{"list", "--local"}, ListFormat: "gem"},
		{ID: "composer", Name: "Composer", Kind: "package-manager", Binary: "composer", Capabilities: installerCapabilities([]string{"global", "show", "--format=json"}), ListArgs: []string{"global", "show", "--format=json"}, ListFormat: "composer-json"},
	}
	switch runtime.GOOS {
	case "darwin":
		return append([]Candidate{
			{ID: "homebrew", Name: "Homebrew", Binary: "brew", Capabilities: installerCapabilities([]string{"list", "--versions"}), ListArgs: []string{"list", "--versions"}, ListFormat: "whitespace"},
			{ID: "macports", Name: "MacPorts", Binary: "port", Capabilities: installerCapabilities([]string{"installed"}), ListArgs: []string{"installed"}, ListFormat: "port"},
		}, languageManagers...)
	case "windows":
		return append([]Candidate{
			{ID: "chocolatey", Name: "Chocolatey", Binary: "choco", Capabilities: installerCapabilities([]string{"list", "--local-only", "--limit-output"}), ListArgs: []string{"list", "--local-only", "--limit-output"}, ListFormat: "pipe"},
			{ID: "winget", Name: "WinGet", Binary: "winget", Capabilities: installerCapabilities([]string{"list", "--accept-source-agreements"}), ListArgs: []string{"list", "--accept-source-agreements"}, ListFormat: "table"},
			{ID: "scoop", Name: "Scoop", Binary: "scoop", Capabilities: installerCapabilities([]string{"list"}), ListArgs: []string{"list"}, ListFormat: "table"},
		}, languageManagers...)
	default:
		return append([]Candidate{
			{ID: "apt", Name: "APT", Binary: "apt-get", Capabilities: installerCapabilities([]string{"list", "--installed"}), ListArgs: []string{"list", "--installed"}, ListFormat: "apt"},
			{ID: "dnf", Name: "DNF", Binary: "dnf", Capabilities: installerCapabilities([]string{"list", "installed"}), ListArgs: []string{"list", "installed"}, ListFormat: "whitespace"},
			{ID: "pacman", Name: "Pacman", Binary: "pacman", Capabilities: installerCapabilities([]string{"-Q"}), ListArgs: []string{"-Q"}, ListFormat: "whitespace"},
			{ID: "snap", Name: "Snap", Binary: "snap", Capabilities: installerCapabilities([]string{"list"}), ListArgs: []string{"list"}, ListFormat: "table"},
			{ID: "flatpak", Name: "Flatpak", Binary: "flatpak", Capabilities: installerCapabilities([]string{"list", "--app", "--columns=application,version"}), ListArgs: []string{"list", "--app", "--columns=application,version"}, ListFormat: "whitespace"},
			{ID: "nix", Name: "Nix", Binary: "nix", Capabilities: installerCapabilities([]string{"profile", "list", "--json"}), ListArgs: []string{"profile", "list", "--json"}, ListFormat: "nix-json"},
			{ID: "apk", Name: "Alpine APK", Binary: "apk", Capabilities: installerCapabilities([]string{"info", "-v"}), ListArgs: []string{"info", "-v"}, ListFormat: "apk"},
		}, languageManagers...)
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
		if strings.TrimSpace(candidate.ID) == "" {
			continue
		}
		binary := ""
		for _, candidateBinary := range candidateBinaries(candidate) {
			if _, err := p.config.LookPath(candidateBinary); err == nil {
				binary = candidateBinary
				break
			}
		}
		if binary == "" {
			continue
		}
		version := p.firstLine(ctx, binary, "--version")
		managerID := "package:manager/" + strings.ToLower(strings.TrimSpace(candidate.ID))
		packages = append(packages, pluginprotocol.PackageObservation{
			ID: managerID, Name: candidate.Name, Kind: candidateKind(candidate), SourceKind: candidateKind(candidate), Roles: []string{"manager"}, Version: version,
			Status: "available", Health: "available", Ready: true, Capabilities: uniqueStrings(candidate.Capabilities), ObservedAt: time.Now().UTC(),
		})
		if len(candidate.ListArgs) == 0 {
			continue
		}
		output, err := p.run(ctx, binary, candidate.ListArgs...)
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

func candidateBinaries(candidate Candidate) []string {
	values := make([]string, 0, 1+len(candidate.Binaries))
	seen := map[string]struct{}{}
	for _, value := range append([]string{candidate.Binary}, candidate.Binaries...) {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	return values
}

func candidateKind(candidate Candidate) string {
	if kind := strings.TrimSpace(candidate.Kind); kind != "" {
		return kind
	}
	return "installer"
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
	if strings.HasSuffix(candidate.ListFormat, "-json") || candidate.ListFormat == "yarn-json" || candidate.ListFormat == "pip-json" || candidate.ListFormat == "composer-json" {
		return parseJSONInstallations(candidate, output, managerID)
	}
	if candidate.ListFormat == "cargo" || candidate.ListFormat == "gem" {
		return parseStructuredInstallations(candidate, output, managerID)
	}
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

func parseJSONInstallations(candidate Candidate, output []byte, managerID string) []pluginprotocol.InstallationObservation {
	type packageVersion struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	var values []packageVersion
	if candidate.ListFormat == "npm-json" {
		var document struct {
			Dependencies map[string]struct {
				Version string `json:"version"`
			} `json:"dependencies"`
		}
		if err := json.Unmarshal(output, &document); err == nil {
			for name, dependency := range document.Dependencies {
				values = append(values, packageVersion{Name: name, Version: dependency.Version})
			}
		}
	} else if candidate.ListFormat == "pip-json" {
		_ = json.Unmarshal(output, &values)
	} else if candidate.ListFormat == "composer-json" {
		var document struct {
			Installed []packageVersion `json:"installed"`
		}
		if err := json.Unmarshal(output, &document); err == nil {
			values = document.Installed
		}
	} else {
		var documents []packageVersion
		if err := json.Unmarshal(output, &documents); err == nil {
			values = documents
		}
	}
	installations := make([]pluginprotocol.InstallationObservation, 0, len(values))
	for _, value := range values {
		name, version := normalizeField(value.Name), normalizeField(value.Version)
		if name == "" {
			continue
		}
		installations = append(installations, pluginprotocol.InstallationObservation{
			ID: "package:" + strings.ToLower(strings.TrimSpace(candidate.ID)) + "/" + safeID(name), PackageID: managerID,
			Name: name, Version: version, Status: "installed", ObservedAt: time.Now().UTC(),
		})
	}
	sort.Slice(installations, func(i, j int) bool { return installations[i].ID < installations[j].ID })
	return installations
}

func parseStructuredInstallations(candidate Candidate, output []byte, managerID string) []pluginprotocol.InstallationObservation {
	installations := []pluginprotocol.InstallationObservation{}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var name, version string
		if candidate.ListFormat == "cargo" {
			parts := strings.Fields(strings.TrimSuffix(line, ":"))
			if len(parts) >= 2 {
				name, version = parts[0], strings.TrimPrefix(parts[1], "v")
			}
		} else if open := strings.IndexByte(line, '('); open > 0 {
			name = strings.TrimSpace(line[:open])
			versions := strings.TrimSuffix(strings.TrimSpace(line[open+1:]), ")")
			if comma := strings.IndexByte(versions, ','); comma >= 0 {
				versions = versions[:comma]
			}
			version = strings.TrimSpace(versions)
		}
		name, version = normalizeField(name), normalizeField(version)
		if name == "" {
			continue
		}
		installations = append(installations, pluginprotocol.InstallationObservation{
			ID: "package:" + strings.ToLower(strings.TrimSpace(candidate.ID)) + "/" + safeID(name), PackageID: managerID,
			Name: name, Version: version, Status: "installed", ObservedAt: time.Now().UTC(),
		})
	}
	sort.Slice(installations, func(i, j int) bool { return installations[i].ID < installations[j].ID })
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
