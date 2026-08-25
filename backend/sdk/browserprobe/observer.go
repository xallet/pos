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
	packages := make([]pluginprotocol.PackageObservation, 0, len(p.config.Candidates))
	for _, candidate := range p.config.Candidates {
		if !p.available(candidate.Paths) {
			continue
		}
		packages = append(packages, pluginprotocol.PackageObservation{
			ID:   "package:manager/browser/" + strings.ToLower(strings.TrimSpace(candidate.ID)),
			Name: candidate.Name, Kind: "browser", Status: "available", Health: "available", Ready: true,
			Capabilities: []string{"browser.runtime"},
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return pluginprotocol.Observation{ResourceCount: len(packages), ReadyCount: len(packages), Packages: packages}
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
