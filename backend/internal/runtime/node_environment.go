package runtime

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const nodeEnvironmentSchema = "xallet.node.environment.v1"

// probeNodeEnvironment returns placement-relevant local facts without
// exporting device identifiers, paths, interfaces, addresses, profiles, or
// credentials into Xallet state.
func probeNodeEnvironment(observedAt time.Time) NodeEnvironment {
	value := NodeEnvironment{
		Schema:       nodeEnvironmentSchema,
		Platform:     runtime.GOOS,
		Architecture: runtime.GOARCH,
		Runtime:      runtime.Version(),
		CPUCount:     runtime.NumCPU(),
		Network:      probeNodeEnvironmentNetwork(),
		Browsers:     probeNodeEnvironmentBrowsers(observedAt),
		ObservedAt:   observedAt,
	}
	_, err := os.Stat("/.dockerenv")
	value.Containerized = err == nil
	return value
}

func probeNodeEnvironmentNetwork() NodeEnvironmentNetwork {
	interfaces, err := net.Interfaces()
	if err != nil {
		return NodeEnvironmentNetwork{}
	}
	value := NodeEnvironmentNetwork{InterfaceCount: len(interfaces)}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		value.Online = true
		addresses, addressErr := iface.Addrs()
		if addressErr != nil {
			continue
		}
		for _, address := range addresses {
			ip, _, parseErr := net.ParseCIDR(address.String())
			if parseErr == nil && ip.IsPrivate() {
				value.PrivateNetwork = true
				break
			}
		}
	}
	return value
}

func probeNodeEnvironmentBrowsers(observedAt time.Time) []NodeEnvironmentBrowser {
	candidates := nodeEnvironmentBrowserCandidates()
	result := make([]NodeEnvironmentBrowser, 0, len(candidates))
	for _, candidate := range candidates {
		available := false
		for _, path := range candidate.paths {
			if path == "" {
				continue
			}
			if strings.ContainsRune(path, filepath.Separator) {
				if _, err := os.Stat(path); err == nil {
					available = true
					break
				}
				continue
			}
			if _, err := exec.LookPath(path); err == nil {
				available = true
				break
			}
		}
		result = append(result, NodeEnvironmentBrowser{
			ID: candidate.id, Name: candidate.name, Available: available, ObservedAt: observedAt,
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func nodeEnvironmentBrowserCandidates() []struct {
	id    string
	name  string
	paths []string
} {
	switch runtime.GOOS {
	case "darwin":
		return []struct {
			id    string
			name  string
			paths []string
		}{
			{"safari", "Safari", []string{"/Applications/Safari.app"}},
			{"google-chrome", "Google Chrome", []string{"/Applications/Google Chrome.app"}},
			{"firefox", "Firefox", []string{"/Applications/Firefox.app"}},
			{"microsoft-edge", "Microsoft Edge", []string{"/Applications/Microsoft Edge.app"}},
		}
	case "windows":
		return []struct {
			id    string
			name  string
			paths []string
		}{
			{"microsoft-edge", "Microsoft Edge", []string{"msedge.exe"}},
			{"google-chrome", "Google Chrome", []string{"chrome.exe"}},
			{"firefox", "Firefox", []string{"firefox.exe"}},
		}
	default:
		return []struct {
			id    string
			name  string
			paths []string
		}{
			{"google-chrome", "Google Chrome", []string{"/usr/bin/google-chrome", "/usr/bin/google-chrome-stable"}},
			{"chromium", "Chromium", []string{"/usr/bin/chromium", "/usr/bin/chromium-browser"}},
			{"firefox", "Firefox", []string{"/usr/bin/firefox"}},
		}
	}
}
