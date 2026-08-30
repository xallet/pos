// Package computerprobe contains placement-safe host environment observation
// shared by the Computer Observer Organizer Package and xalletd's unconfigured
// development fallback.
package computerprobe

import (
	"context"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
)

const Schema = "xallet.computer.v1"

type CommandRunner func(context.Context, string, ...string) ([]byte, error)
type ReadFile func(string) ([]byte, error)
type Stat func(string) error
type LookupEnv func(string) (string, bool)
type Interfaces func() ([]net.Interface, error)
type InterfaceAddrs func(net.Interface) ([]net.Addr, error)

type Config struct {
	OS         string
	Arch       string
	Runtime    string
	CPUCount   func() int
	Run        CommandRunner
	ReadFile   ReadFile
	Stat       Stat
	LookupEnv  LookupEnv
	Interfaces Interfaces
	Addrs      InterfaceAddrs
	ObservedAt func() time.Time
}

type Probe struct{ config Config }

func New(config Config) Probe {
	if strings.TrimSpace(config.OS) == "" {
		config.OS = runtime.GOOS
	}
	if strings.TrimSpace(config.Arch) == "" {
		config.Arch = runtime.GOARCH
	}
	if strings.TrimSpace(config.Runtime) == "" {
		config.Runtime = runtime.Version()
	}
	if config.CPUCount == nil {
		config.CPUCount = runtime.NumCPU
	}
	if config.Run == nil {
		config.Run = func(ctx context.Context, command string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, command, args...).Output()
		}
	}
	if config.ReadFile == nil {
		config.ReadFile = os.ReadFile
	}
	if config.Stat == nil {
		config.Stat = func(path string) error { _, err := os.Stat(path); return err }
	}
	if config.LookupEnv == nil {
		config.LookupEnv = os.LookupEnv
	}
	if config.Interfaces == nil {
		config.Interfaces = net.Interfaces
	}
	if config.Addrs == nil {
		config.Addrs = func(iface net.Interface) ([]net.Addr, error) { return iface.Addrs() }
	}
	if config.ObservedAt == nil {
		config.ObservedAt = func() time.Time { return time.Now().UTC() }
	}
	return Probe{config: config}
}

func (p Probe) Observe(ctx context.Context, request computerprotocol.Request) (computerprotocol.Response, error) {
	if err := request.Validate(); err != nil {
		return computerprotocol.Response{}, err
	}
	observedAt := p.config.ObservedAt().UTC()
	cpuCount := p.config.CPUCount()
	return computerprotocol.Response{
		Protocol: computerprotocol.Version, RequestID: request.RequestID, OK: true,
		Schema: Schema, Platform: p.config.OS, Architecture: p.config.Arch,
		Runtime: p.config.Runtime, CPUCount: cpuCount,
		CPUCapacity: p.cpuCapacity(float64(cpuCount)), MemoryCapacityBytes: p.memoryCapacity(ctx),
		Containerized: p.containerized(), Network: ObserveNetwork(p.config.Interfaces, p.config.Addrs), ObservedAt: observedAt,
	}, nil
}

func (p Probe) cpuCapacity(hostCapacity float64) float64 {
	if p.config.OS != "linux" {
		return hostCapacity
	}
	return LinuxCPUCapacity(p.config.ReadFile, hostCapacity)
}

func (p Probe) memoryCapacity(ctx context.Context) uint64 {
	switch p.config.OS {
	case "darwin":
		output, err := p.config.Run(ctx, "sysctl", "-n", "hw.memsize")
		if err != nil {
			return 0
		}
		return ParseMemoryCapacityBytes(string(output), 1)
	case "linux":
		return LinuxMemoryCapacityBytes(p.config.ReadFile)
	default:
		return 0
	}
}

// ObserveNetwork returns routing-relevant shape without exposing interface
// names, addresses, MAC addresses, gateways, or DNS configuration.
func ObserveNetwork(interfacesFn Interfaces, addrsFn InterfaceAddrs) computerprotocol.Network {
	if interfacesFn == nil {
		interfacesFn = net.Interfaces
	}
	if addrsFn == nil {
		addrsFn = func(iface net.Interface) ([]net.Addr, error) { return iface.Addrs() }
	}
	interfaces, err := interfacesFn()
	if err != nil {
		return computerprotocol.Network{}
	}
	value := computerprotocol.Network{InterfaceCount: len(interfaces)}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		value.Online = true
		addresses, addressErr := addrsFn(iface)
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

func (p Probe) containerized() bool {
	if value, ok := p.config.LookupEnv("container"); ok && strings.TrimSpace(value) != "" {
		return true
	}
	if p.config.Stat("/.dockerenv") == nil {
		return true
	}
	data, err := p.config.ReadFile("/proc/1/cgroup")
	if err != nil {
		return false
	}
	content := strings.ToLower(string(data))
	return strings.Contains(content, "/docker/") || strings.Contains(content, "/containerd/") || strings.Contains(content, "/podman/") || strings.Contains(content, "/kubepods/")
}

func LinuxCPUCapacity(readFile ReadFile, hostCapacity float64) float64 {
	quota, period := uint64(0), uint64(0)
	if payload, err := readFile("/sys/fs/cgroup/cpu.max"); err == nil {
		fields := strings.Fields(string(payload))
		if len(fields) >= 2 && fields[0] != "max" {
			quota, period = ParseMemoryCapacityBytes(fields[0], 1), ParseMemoryCapacityBytes(fields[1], 1)
		}
	}
	if quota == 0 || period == 0 {
		if quotaPayload, quotaErr := readFile("/sys/fs/cgroup/cpu/cpu.cfs_quota_us"); quotaErr == nil {
			if periodPayload, periodErr := readFile("/sys/fs/cgroup/cpu/cpu.cfs_period_us"); periodErr == nil {
				quota, period = ParseMemoryCapacityBytes(string(quotaPayload), 1), ParseMemoryCapacityBytes(string(periodPayload), 1)
			}
		}
	}
	if quota == 0 || period == 0 {
		return hostCapacity
	}
	capacity := float64(quota) / float64(period)
	if capacity <= 0 || (hostCapacity > 0 && capacity > hostCapacity) {
		return hostCapacity
	}
	return capacity
}

func LinuxMemoryCapacityBytes(readFile ReadFile) uint64 {
	hostMemory := uint64(0)
	if payload, err := readFile("/proc/meminfo"); err == nil {
		for _, line := range strings.Split(string(payload), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && fields[0] == "MemTotal:" {
				hostMemory = ParseMemoryCapacityBytes(fields[1], 1024)
				break
			}
		}
	}
	cgroupMemory := uint64(0)
	for _, path := range []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"} {
		payload, err := readFile(path)
		if err != nil || strings.TrimSpace(string(payload)) == "max" {
			continue
		}
		if limit := ParseMemoryCapacityBytes(string(payload), 1); limit > 0 {
			cgroupMemory = limit
			break
		}
	}
	switch {
	case hostMemory == 0:
		return cgroupMemory
	case cgroupMemory == 0 || cgroupMemory >= hostMemory:
		return hostMemory
	default:
		return cgroupMemory
	}
}

func ParseMemoryCapacityBytes(value string, multiplier uint64) uint64 {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil || multiplier == 0 || parsed > ^uint64(0)/multiplier {
		return 0
	}
	return parsed * multiplier
}
