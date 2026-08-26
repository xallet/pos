// Package browserprobe contains native browser discovery mechanics shared by
// the Browser Manager Package and xalletd's development fallback.
package browserprobe

import (
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type Candidate struct {
	ID    string
	Name  string
	Paths []string
}

type Config struct {
	Candidates []Candidate
	LookPath   func(string) (string, error)
	PathExists func(string) bool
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
	if config.PathExists == nil {
		config.PathExists = func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		}
	}
	return Probe{config: config}
}

func DefaultCandidates() []Candidate {
	switch runtime.GOOS {
	case "darwin":
		return []Candidate{
			{ID: "safari", Name: "Safari", Paths: []string{"/Applications/Safari.app"}},
			{ID: "google-chrome", Name: "Google Chrome", Paths: []string{"/Applications/Google Chrome.app"}},
			{ID: "firefox", Name: "Firefox", Paths: []string{"/Applications/Firefox.app"}},
			{ID: "microsoft-edge", Name: "Microsoft Edge", Paths: []string{"/Applications/Microsoft Edge.app"}},
		}
	case "windows":
		return []Candidate{
			{ID: "microsoft-edge", Name: "Microsoft Edge", Paths: []string{"msedge.exe"}},
			{ID: "google-chrome", Name: "Google Chrome", Paths: []string{"chrome.exe"}},
			{ID: "firefox", Name: "Firefox", Paths: []string{"firefox.exe"}},
		}
	default:
		return []Candidate{
			{ID: "google-chrome", Name: "Google Chrome", Paths: []string{"/usr/bin/google-chrome", "/usr/bin/google-chrome-stable"}},
			{ID: "chromium", Name: "Chromium", Paths: []string{"/usr/bin/chromium", "/usr/bin/chromium-browser"}},
			{ID: "firefox", Name: "Firefox", Paths: []string{"/usr/bin/firefox"}},
		}
	}
}

func (p Probe) Observe() pluginprotocol.Observation {
	packages := make([]pluginprotocol.PackageObservation, 0, len(p.config.Candidates)*2)
	relations := make([]pluginprotocol.PackageRelationObservation, 0, len(p.config.Candidates))
	for _, candidate := range p.config.Candidates {
		if !p.available(candidate.Paths) {
			continue
		}
		browserID := strings.ToLower(strings.TrimSpace(candidate.ID))
		if browserID == "" {
			continue
		}
		managerID := "package:manager/browser/" + browserID
		packages = append(packages, pluginprotocol.PackageObservation{
			ID: managerID, Name: candidate.Name, Kind: "browser", SourceKind: "browser",
			Roles: []string{"manager"}, Status: "available", Health: "available", Ready: true,
			Capabilities: []string{"browser.runtime"},
		})
		engineName, capabilities := browserEngineDefinition(browserID)
		if engineName == "" {
			continue
		}
		builderID := "package:builder/browser-engine/" + browserID
		packages = append(packages, pluginprotocol.PackageObservation{
			ID: builderID, Name: engineName, Kind: "browser-engine", SourceKind: "browser-engine",
			Roles: []string{"builder"}, Status: "available", Health: "available", Ready: true,
			Capabilities: capabilities,
		})
		relations = append(relations, pluginprotocol.PackageRelationObservation{
			From: managerID, To: builderID, Kind: "hosts", Evidence: []string{"application.bundle"}, Confidence: "high",
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	sort.Slice(relations, func(i, j int) bool {
		if relations[i].From == relations[j].From {
			return relations[i].To < relations[j].To
		}
		return relations[i].From < relations[j].From
	})
	return pluginprotocol.Observation{ResourceCount: len(packages), ReadyCount: len(packages), Packages: packages, Relations: relations}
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

func (p Probe) available(paths []string) bool {
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			continue
		}
		if strings.ContainsAny(path, `/\\`) {
			if p.config.PathExists(path) {
				return true
			}
			continue
		}
		if _, err := p.config.LookPath(path); err == nil {
			return true
		}
	}
	return false
}
