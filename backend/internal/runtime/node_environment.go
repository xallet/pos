package runtime

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const computerSchema = "xallet.computer.v1"

// probeComputer returns placement-relevant local facts without
// exporting device identifiers, paths, interfaces, addresses, profiles, or
// credentials into Xallet state.
func probeComputer(observedAt time.Time) Computer {
	cpuCount := runtime.NumCPU()
	value := Computer{
		Schema:              computerSchema,
		Platform:            runtime.GOOS,
		Architecture:        runtime.GOARCH,
		Runtime:             runtime.Version(),
		CPUCount:            cpuCount,
		CPUCapacity:         probeComputerCPUCapacity(float64(cpuCount)),
		MemoryCapacityBytes: probeComputerMemoryCapacityBytes(),
		Network:             probeComputerNetwork(),
		ObservedAt:          observedAt,
	}
	_, err := os.Stat("/.dockerenv")
	value.Containerized = err == nil
	return value
}

func probeComputerCPUCapacity(hostCPUCapacity float64) float64 {
	if runtime.GOOS != "linux" {
		return hostCPUCapacity
	}
	return linuxCPUCapacity(os.ReadFile, hostCPUCapacity)
}

// linuxCPUCapacity returns the effective cgroup CPU quota when one exists.
// CPU count remains topology information; CPU capacity is the safe execution
// budget used for scheduling and resource-limit validation.
func linuxCPUCapacity(readFile func(string) ([]byte, error), hostCPUCapacity float64) float64 {
	quota, period := uint64(0), uint64(0)
	if payload, err := readFile("/sys/fs/cgroup/cpu.max"); err == nil {
		fields := strings.Fields(string(payload))
		if len(fields) >= 2 && fields[0] != "max" {
			quota = parseMemoryCapacityBytes(fields[0], 1)
			period = parseMemoryCapacityBytes(fields[1], 1)
		}
	}
	if quota == 0 || period == 0 {
		if quotaPayload, quotaErr := readFile("/sys/fs/cgroup/cpu/cpu.cfs_quota_us"); quotaErr == nil {
			if periodPayload, periodErr := readFile("/sys/fs/cgroup/cpu/cpu.cfs_period_us"); periodErr == nil {
				quota = parseMemoryCapacityBytes(string(quotaPayload), 1)
				period = parseMemoryCapacityBytes(string(periodPayload), 1)
			}
		}
	}
	if quota == 0 || period == 0 {
		return hostCPUCapacity
	}
	capacity := float64(quota) / float64(period)
	if capacity <= 0 {
		return hostCPUCapacity
	}
	if hostCPUCapacity > 0 && capacity > hostCPUCapacity {
		return hostCPUCapacity
	}
	return capacity
}

// probeComputerMemoryCapacityBytes returns only the total allocatable host
// memory. It intentionally does not collect process state, swap details,
// memory maps, or any user-specific information. Unsupported platforms report
// zero rather than guessing a capacity.
func probeComputerMemoryCapacityBytes() uint64 {
	switch runtime.GOOS {
	case "darwin":
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		output, err := exec.CommandContext(ctx, "sysctl", "-n", "hw.memsize").Output()
		if err != nil {
			return 0
		}
		return parseMemoryCapacityBytes(string(output), 1)
	case "linux":
		return linuxMemoryCapacityBytes(os.ReadFile)
	}
	return 0
}

// linuxMemoryCapacityBytes returns the effective allocatable memory, not only
// the physical host total. A containerized xalletd can have a cgroup memory
// ceiling much smaller than /proc/meminfo; use the smaller known value so
// placement cannot overcommit the daemon's own execution boundary.
func linuxMemoryCapacityBytes(readFile func(string) ([]byte, error)) uint64 {
	hostMemory := uint64(0)
	if payload, err := readFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(payload), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "MemTotal:" {
				hostMemory = parseMemoryCapacityBytes(fields[1], 1024)
				break
			}
		}
	}
	cgroupMemory := uint64(0)
	for _, path := range []string{
		"/sys/fs/cgroup/memory.max",                   // cgroup v2
		"/sys/fs/cgroup/memory/memory.limit_in_bytes", // cgroup v1
	} {
		payload, err := readFile(path)
		if err != nil || strings.TrimSpace(string(payload)) == "max" {
			continue
		}
		if limit := parseMemoryCapacityBytes(string(payload), 1); limit > 0 {
			cgroupMemory = limit
			break
		}
	}
	switch {
	case hostMemory == 0:
		return cgroupMemory
	case cgroupMemory == 0:
		return hostMemory
	case cgroupMemory < hostMemory:
		return cgroupMemory
	default:
		return hostMemory
	}
}

func parseMemoryCapacityBytes(value string, multiplier uint64) uint64 {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil || multiplier == 0 || parsed > ^uint64(0)/multiplier {
		return 0
	}
	return parsed * multiplier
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

// computerBrowserManagers reports browser applications as observed Manager
// Packages. A browser may be installed by another package manager, but its
// runtime role is to manage browser contexts, tabs, and extension capabilities.
func computerBrowserManagers(observedAt time.Time) []HostRuntimePackage {
	candidates := computerBrowserCandidates()
	result := make([]HostRuntimePackage, 0, len(candidates))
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
			result = append(result, HostRuntimePackage{
				Schema: "xallet.runtime.package.v1", ID: browserManagerPackageID(candidate.id),
				Name: candidate.name, Roles: []PackageRole{PackageRoleManager}, SourceKind: "browser", Capabilities: []string{"browser.runtime"},
				Ownership: "observed", Status: "available", ObservedAt: observedAt,
			})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func browserManagerPackageID(browser string) string { return "package:manager/browser/" + browser }

// browserBuilderPackages projects the execution engine bundled inside each
// observed browser application. The browser remains the Manager; its web and
// JavaScript engine is the Builder that can execute browser Workers.
func browserBuilderPackages(packages []HostRuntimePackage, observedAt time.Time) ([]HostRuntimePackage, []HostRuntimeRelation) {
	builders := []HostRuntimePackage{}
	relations := []HostRuntimeRelation{}
	for _, manager := range packages {
		if !packageHasRole(manager, PackageRoleManager) || manager.SourceKind != "browser" {
			continue
		}
		browserID := strings.TrimPrefix(manager.ID, "package:manager/browser/")
		engineName, capabilities := browserEngineDefinition(browserID)
		if engineName == "" {
			continue
		}
		builderID := "package:builder/browser-engine/" + browserID
		builders = append(builders, HostRuntimePackage{
			Schema: "xallet.runtime.package.v1", ID: builderID, Name: engineName,
			Roles: []PackageRole{PackageRoleBuilder}, SourceKind: "browser-engine",
			Capabilities: capabilities, Ownership: manager.Ownership, Status: manager.Status, ObservedAt: observedAt,
		})
		relations = append(relations, HostRuntimeRelation{
			Schema: "xallet.runtime.relation.v1", From: manager.ID, To: builderID,
			Kind: "hosts", Evidence: []string{"application.bundle"}, Confidence: "high", ObservedAt: observedAt,
		})
	}
	sort.Slice(builders, func(i, j int) bool { return builders[i].ID < builders[j].ID })
	return builders, relations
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

// browserManagerPackageRelations links an installer-observed package to the
// app Manager it provides. The relation is emitted only when both sides were
// independently observed, so it never guesses that a package manager owns a
// browser merely because that browser happens to be installed.
func browserManagerPackageRelations(managers []HostRuntimePackage, installations []HostRuntimeInstallation, observedAt time.Time) []HostRuntimeRelation {
	browsers := map[string]bool{}
	for _, manager := range managers {
		if packageHasRole(manager, PackageRoleManager) && manager.SourceKind == "browser" {
			browsers[manager.ID] = true
		}
	}
	relations := []HostRuntimeRelation{}
	for _, pkg := range installations {
		candidate := browserManagerPackageID(normalizeBrowserContextBrowser(pkg.Name))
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
