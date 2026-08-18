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

const computerSchema = "xallet.computer.v1"

// probeComputer returns placement-relevant local facts without
// exporting device identifiers, paths, interfaces, addresses, profiles, or
// credentials into Xallet state.
func probeComputer(observedAt time.Time) Computer {
	value := Computer{
		Schema:       computerSchema,
		Platform:     runtime.GOOS,
		Architecture: runtime.GOARCH,
		Runtime:      runtime.Version(),
		CPUCount:     runtime.NumCPU(),
		Network:      probeComputerNetwork(),
		ObservedAt:   observedAt,
	}
	_, err := os.Stat("/.dockerenv")
	value.Containerized = err == nil
	return value
}

func probeComputerNetwork() ComputerNetwork {
	interfaces, err := net.Interfaces()
	if err != nil {
		return ComputerNetwork{}
	}
	value := ComputerNetwork{InterfaceCount: len(interfaces)}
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

// computerBrowserManagers reports browser applications as observed Computer
// Managers. A browser may be installed by another package manager, but its
// runtime role is to manage browser contexts, tabs, and extension capabilities.
func computerBrowserManagers(observedAt time.Time) []HostRuntimeManager {
	candidates := computerBrowserCandidates()
	result := make([]HostRuntimeManager, 0, len(candidates))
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
		if available {
			result = append(result, HostRuntimeManager{
				Schema: "xallet.runtime.manager.v1", ID: browserManagerID(candidate.id),
				Name: candidate.name, ManagerType: "browser", Capabilities: []string{"browser.runtime"},
				Ownership: "observed", ObservedAt: observedAt,
			})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func browserManagerID(browser string) string { return "manager:browser/" + browser }

// browserManagerPackageRelations links an installer-observed package to the
// app Manager it provides. The relation is emitted only when both sides were
// independently observed, so it never guesses that a package manager owns a
// browser merely because that browser happens to be installed.
func browserManagerPackageRelations(managers []HostRuntimeManager, packages []HostRuntimePackage, observedAt time.Time) []HostRuntimeRelation {
	browsers := map[string]bool{}
	for _, manager := range managers {
		if manager.ManagerType == "browser" {
			browsers[manager.ID] = true
		}
	}
	relations := []HostRuntimeRelation{}
	for _, pkg := range packages {
		candidate := browserManagerID(normalizeBrowserContextBrowser(pkg.Name))
		if !browsers[candidate] {
			continue
		}
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: pkg.ID, To: candidate,
			Kind: "provides", Evidence: []string{"package.inventory"}, Confidence: "high", ObservedAt: observedAt,
		})
	}
	return relations
}

func computerBrowserCandidates() []struct {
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
