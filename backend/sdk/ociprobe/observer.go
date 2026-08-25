// Package ociprobe contains normalized OCI engine observation mechanics shared
// by the OCI Manager Packages and xalletd's unconfigured development fallback.
package ociprobe

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	ociProtocol "github.com/akive/xallet/backend/protocol/oci"
)

type CommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, binary, args...).CombinedOutput()
}

type Config struct {
	Runner CommandRunner
	OS     string
	Arch   string
	Now    func() time.Time
}

type Probe struct{ config Config }

func New(config Config) Probe {
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	if strings.TrimSpace(config.OS) == "" {
		config.OS = runtime.GOOS
	}
	if strings.TrimSpace(config.Arch) == "" {
		config.Arch = runtime.GOARCH
	}
	if config.Now == nil {
		config.Now = func() time.Time { return time.Now().UTC() }
	}
	return Probe{config: config}
}

func (p Probe) Observe(ctx context.Context, engineID, binary string) ociProtocol.EngineObservation {
	now := p.config.Now().UTC()
	engineID = strings.ToLower(strings.TrimSpace(engineID))
	if strings.TrimSpace(binary) == "" {
		binary = defaultBinary(engineID)
	}
	if strings.TrimSpace(binary) == "" {
		return unavailableEngine(engineID, now, errors.New("unknown engine"))
	}
	switch engineID {
	case "docker":
		return p.probeDocker(ctx, binary, now)
	case "podman":
		return p.probePodman(ctx, binary, now)
	case "apple-container":
		return p.probeAppleContainer(ctx, binary, now)
	default:
		return unavailableEngine(engineID, now, errors.New("unknown engine"))
	}
}

func (p Probe) probeDocker(ctx context.Context, binary string, now time.Time) ociProtocol.EngineObservation {
	versionOutput, err := p.config.Runner.Run(ctx, binary, "version", "--format", "{{.Server.Version}}")
	if err != nil {
		return unavailableEngine("docker", now, commandError(versionOutput, err))
	}
	infoOutput, err := p.config.Runner.Run(ctx, binary, "info", "--format", "{{json .}}")
	if err != nil {
		return unavailableEngine("docker", now, commandError(infoOutput, err))
	}
	var info map[string]any
	if err := json.Unmarshal(infoOutput, &info); err != nil {
		return unavailableEngine("docker", now, errors.New("runtime engine info was invalid"))
	}
	platform := enginePlatform(engineStringValue(info, "OSType"), engineStringValue(info, "Architecture"))
	rootless := containsJSONText(info["SecurityOptions"], "rootless")
	gpu := containsJSONText(info["Runtimes"], "nvidia") || containsJSONText(info["GenericResources"], "gpu")
	return availableEngine("docker", strings.TrimSpace(string(versionOutput)), platform, rootless, gpu, now)
}

func (p Probe) probePodman(ctx context.Context, binary string, now time.Time) ociProtocol.EngineObservation {
	output, err := p.config.Runner.Run(ctx, binary, "info", "--format", "json")
	if err != nil {
		return unavailableEngine("podman", now, commandError(output, err))
	}
	var info map[string]any
	if err := json.Unmarshal(output, &info); err != nil {
		return unavailableEngine("podman", now, errors.New("runtime engine info was invalid"))
	}
	host := objectValue(info, "host")
	version := objectValue(info, "version")
	security := objectValue(host, "security")
	platform := enginePlatform(engineStringValue(host, "os"), engineStringValue(host, "arch"))
	return availableEngine("podman", engineStringValue(version, "Version", "version"), platform, boolValue(security, "rootless"), false, now)
}

func (p Probe) probeAppleContainer(ctx context.Context, binary string, now time.Time) ociProtocol.EngineObservation {
	if output, err := p.config.Runner.Run(ctx, binary, "system", "status", "--format", "json"); err != nil {
		return unavailableEngine("apple-container", now, commandError(output, err))
	}
	version := ""
	if output, err := p.config.Runner.Run(ctx, binary, "--version"); err == nil {
		version = normalizeVersionOutput(string(output))
	}
	observation := availableEngine("apple-container", version, enginePlatform("linux", p.config.Arch), false, false, now)
	observation.Limitations = []string{"hardware.apple-silicon", "host-access.requires-dns-domain", "platform.macos26"}
	if p.config.OS != "darwin" || normalizeArchitecture(p.config.Arch) != "arm64" {
		observation.Available = false
		observation.Health = "unavailable"
		observation.Error = "apple-container requires Apple silicon and macOS"
	}
	return observation
}

func defaultBinary(engineID string) string {
	switch engineID {
	case "docker":
		return "docker"
	case "podman":
		return "podman"
	case "apple-container":
		return "container"
	default:
		return ""
	}
}

func availableEngine(id, version, platform string, rootless, gpu bool, observedAt time.Time) ociProtocol.EngineObservation {
	capabilities := []string{"health.exec", "image.oci", "network.tcp", "network.udp", "registry.auth", "secret.env", "volume.bind", "volume.named"}
	if id == "docker" || id == "podman" {
		capabilities = append(capabilities, "container.exec", "container.metrics", "device.mount", "events.container", "health.container", "image.prune", "network.user", "resource.limits", "volume.lifecycle")
	}
	if gpu {
		capabilities = append(capabilities, "device.gpu")
	}
	if platform != "" {
		capabilities = append(capabilities, "platform."+strings.ReplaceAll(platform, "/", "."))
	}
	sort.Strings(capabilities)
	return ociProtocol.EngineObservation{EngineID: id, Available: true, Health: "healthy", Version: version, Platform: platform, Rootless: rootless, Interfaces: []string{"xri", "xni", "xsi"}, Capabilities: capabilities, ObservedAt: observedAt}
}

func unavailableEngine(id string, observedAt time.Time, err error) ociProtocol.EngineObservation {
	message := "runtime probe failed"
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		message = err.Error()
	}
	return ociProtocol.EngineObservation{EngineID: id, Available: false, Health: "unavailable", Interfaces: []string{"xri", "xni", "xsi"}, Capabilities: []string{}, Error: message, ObservedAt: observedAt}
}

func commandError(output []byte, err error) error {
	details := strings.ToLower(string(output))
	switch {
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(details, "deadline exceeded"):
		return errors.New("runtime probe timed out")
	case errors.Is(err, exec.ErrNotFound), strings.Contains(details, "command not found"), strings.Contains(details, "executable file not found"):
		return errors.New("runtime command is not installed")
	case strings.Contains(details, "cannot connect"), strings.Contains(details, "connection refused"), strings.Contains(details, "connection reset"), strings.Contains(details, "connection is unavailable"):
		return errors.New("runtime connection is unavailable")
	case strings.Contains(details, "permission denied"), strings.Contains(details, "operation not permitted"):
		return errors.New("runtime command permission was denied")
	default:
		return errors.New("runtime probe failed")
	}
}

func enginePlatform(osName, arch string) string {
	osName = strings.TrimSpace(strings.ToLower(osName))
	arch = normalizeArchitecture(arch)
	if osName == "" || arch == "" {
		return ""
	}
	return osName + "/" + arch
}

func normalizeArchitecture(value string) string {
	switch strings.TrimSpace(strings.ToLower(value)) {
	case "x86_64", "x86-64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	default:
		return strings.TrimSpace(strings.ToLower(value))
	}
}

func engineStringValue(object map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := object[key].(string); ok {
			return value
		}
	}
	return ""
}

func boolValue(object map[string]any, key string) bool {
	value, _ := object[key].(bool)
	return value
}

func objectValue(object map[string]any, key string) map[string]any {
	value, _ := object[key].(map[string]any)
	if value == nil {
		return map[string]any{}
	}
	return value
}

func containsJSONText(value any, needle string) bool {
	payload, _ := json.Marshal(value)
	return strings.Contains(strings.ToLower(string(payload)), strings.ToLower(needle))
}

func normalizeVersionOutput(value string) string {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}
