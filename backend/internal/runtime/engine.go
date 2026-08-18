package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type EngineID string

const (
	EngineDocker         EngineID = "docker"
	EnginePodman         EngineID = "podman"
	EngineAppleContainer EngineID = "apple-container"
)

type EngineInventory struct {
	EngineID     EngineID  `json:"engineId"`
	Available    bool      `json:"available"`
	Health       string    `json:"health,omitempty"`
	Version      string    `json:"version,omitempty"`
	Platform     string    `json:"platform,omitempty"`
	Rootless     bool      `json:"rootless,omitempty"`
	Interfaces   []string  `json:"interfaces,omitempty"`
	Capabilities []string  `json:"capabilities"`
	Limitations  []string  `json:"limitations,omitempty"`
	Error        string    `json:"error,omitempty"`
	ObservedAt   time.Time `json:"observedAt"`
}

type EngineProbe interface {
	ID() EngineID
	Probe(context.Context) EngineInventory
}

type ProbeCommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type InputProbeCommandRunner interface {
	RunInput(context.Context, []byte, string, ...string) ([]byte, error)
}

type EnvironmentProbeCommandRunner interface {
	RunEnvironment(context.Context, map[string]string, string, ...string) ([]byte, error)
}

type ExecProbeCommandRunner struct{}

func (ExecProbeCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

func (ExecProbeCommandRunner) RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Stdin = bytes.NewReader(input)
	return command.CombinedOutput()
}

func (ExecProbeCommandRunner) RunEnvironment(
	ctx context.Context,
	environment map[string]string,
	name string,
	args ...string,
) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	command.Env = os.Environ()
	for key, value := range environment {
		command.Env = append(command.Env, key+"="+value)
	}
	return command.CombinedOutput()
}

type CLIEngineProbe struct {
	id           EngineID
	runner       ProbeCommandRunner
	probeTimeout time.Duration
}

func NewCLIEngineProbe(id EngineID, runner ProbeCommandRunner) *CLIEngineProbe {
	if runner == nil {
		runner = ExecProbeCommandRunner{}
	}
	return &CLIEngineProbe{id: id, runner: runner, probeTimeout: 5 * time.Second}
}

func (p *CLIEngineProbe) ID() EngineID { return p.id }

func (p *CLIEngineProbe) Probe(ctx context.Context) EngineInventory {
	timeout := p.probeTimeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	now := time.Now().UTC()
	switch p.id {
	case EngineDocker:
		return p.probeDocker(probeCtx, now)
	case EnginePodman:
		return p.probePodman(probeCtx, now)
	case EngineAppleContainer:
		return p.probeAppleContainer(probeCtx, now)
	default:
		return unavailableEngine(p.id, now, "unknown engine")
	}
}

func (p *CLIEngineProbe) probeDocker(ctx context.Context, now time.Time) EngineInventory {
	versionOutput, err := p.runner.Run(ctx, "docker", "version", "--format", "{{.Server.Version}}")
	if err != nil {
		return unavailableEngine(EngineDocker, now, commandError(versionOutput, err))
	}
	infoOutput, err := p.runner.Run(ctx, "docker", "info", "--format", "{{json .}}")
	if err != nil {
		return unavailableEngine(EngineDocker, now, commandError(infoOutput, err))
	}

	var info map[string]any
	if err := json.Unmarshal(infoOutput, &info); err != nil {
		return unavailableEngine(EngineDocker, now, "decode docker info: "+err.Error())
	}
	platform := enginePlatform(engineStringValue(info, "OSType"), engineStringValue(info, "Architecture"))
	rootless := containsJSONText(info["SecurityOptions"], "rootless")
	gpu := containsJSONText(info["Runtimes"], "nvidia") || containsJSONText(info["GenericResources"], "gpu")
	return availableEngine(EngineDocker, strings.TrimSpace(string(versionOutput)), platform, rootless, gpu, now)
}

func (p *CLIEngineProbe) probePodman(ctx context.Context, now time.Time) EngineInventory {
	output, err := p.runner.Run(ctx, "podman", "info", "--format", "json")
	if err != nil {
		return unavailableEngine(EnginePodman, now, commandError(output, err))
	}

	var info map[string]any
	if err := json.Unmarshal(output, &info); err != nil {
		return unavailableEngine(EnginePodman, now, "decode podman info: "+err.Error())
	}
	host := objectValue(info, "host")
	version := objectValue(info, "version")
	security := objectValue(host, "security")
	platform := enginePlatform(engineStringValue(host, "os"), engineStringValue(host, "arch"))
	rootless := boolValue(security, "rootless")
	return availableEngine(EnginePodman, engineStringValue(version, "Version", "version"), platform, rootless, false, now)
}

func (p *CLIEngineProbe) probeAppleContainer(ctx context.Context, now time.Time) EngineInventory {
	statusOutput, err := p.runner.Run(ctx, "container", "system", "status", "--format", "json")
	if err != nil {
		return unavailableEngine(EngineAppleContainer, now, commandError(statusOutput, err))
	}
	versionOutput, versionErr := p.runner.Run(ctx, "container", "--version")
	version := ""
	if versionErr == nil {
		version = normalizeVersionOutput(string(versionOutput))
	}
	inventory := availableEngine(
		EngineAppleContainer,
		version,
		enginePlatform("linux", runtime.GOARCH),
		false,
		false,
		now,
	)
	inventory.Limitations = []string{
		"hardware.apple-silicon",
		"host-access.requires-dns-domain",
		"platform.macos26",
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		inventory.Available = false
		inventory.Error = "apple-container requires Apple silicon and macOS"
	}
	return inventory
}

func availableEngine(id EngineID, version, platform string, rootless, gpu bool, observedAt time.Time) EngineInventory {
	capabilities := []string{
		"health.exec",
		"image.oci",
		"network.tcp",
		"network.udp",
		"registry.auth",
		"secret.env",
		"volume.bind",
		"volume.named",
	}
	if id == EngineDocker || id == EnginePodman {
		capabilities = append(capabilities,
			"container.exec",
			"container.metrics",
			"device.mount",
			"events.container",
			"health.container",
			"image.prune",
			"network.user",
			"resource.limits",
			"volume.lifecycle",
		)
	}
	if gpu {
		capabilities = append(capabilities, "device.gpu")
	}
	if platform != "" {
		capabilities = append(capabilities, "platform."+strings.ReplaceAll(platform, "/", "."))
	}
	sort.Strings(capabilities)
	return EngineInventory{
		EngineID:     id,
		Available:    true,
		Health:       "healthy",
		Version:      version,
		Platform:     platform,
		Rootless:     rootless,
		Interfaces:   []string{"xri", "xni", "xsi"},
		Capabilities: capabilities,
		ObservedAt:   observedAt,
	}
}

func unavailableEngine(id EngineID, observedAt time.Time, message string) EngineInventory {
	return EngineInventory{
		EngineID:     id,
		Available:    false,
		Health:       "unavailable",
		Interfaces:   []string{"xri", "xni", "xsi"},
		Capabilities: []string{},
		Error:        message,
		ObservedAt:   observedAt,
	}
}

type EngineRegistry struct {
	mu         sync.RWMutex
	probes     []EngineProbe
	inventory  map[EngineID]EngineInventory
	inFlight   map[EngineID]bool
	probeLimit time.Duration
}

func NewEngineRegistry(probes ...EngineProbe) *EngineRegistry {
	if len(probes) == 0 {
		probes = []EngineProbe{
			NewCLIEngineProbe(EngineDocker, nil),
			NewCLIEngineProbe(EnginePodman, nil),
			NewCLIEngineProbe(EngineAppleContainer, nil),
		}
	}
	return &EngineRegistry{
		probes:     append([]EngineProbe(nil), probes...),
		inventory:  map[EngineID]EngineInventory{},
		inFlight:   map[EngineID]bool{},
		probeLimit: 5 * time.Second,
	}
}

func (r *EngineRegistry) ProbeAll(ctx context.Context) []EngineInventory {
	results := make(chan EngineInventory, len(r.probes))
	for _, probe := range r.probes {
		go func(probe EngineProbe) {
			results <- r.probeBounded(ctx, probe)
		}(probe)
	}

	inventories := make([]EngineInventory, 0, len(r.probes))
	for range r.probes {
		inventories = append(inventories, cloneEngineInventory(<-results))
	}
	sort.Slice(inventories, func(i, j int) bool {
		return enginePriority(inventories[i].EngineID) < enginePriority(inventories[j].EngineID)
	})

	r.mu.Lock()
	r.inventory = make(map[EngineID]EngineInventory, len(inventories))
	for _, inventory := range inventories {
		r.inventory[inventory.EngineID] = cloneEngineInventory(inventory)
	}
	r.mu.Unlock()
	return inventories
}

func (r *EngineRegistry) probeBounded(ctx context.Context, probe EngineProbe) EngineInventory {
	id := probe.ID()
	if !r.beginProbe(id) {
		return unavailableEngine(id, time.Now().UTC(), "runtime probe is still running")
	}
	probeCtx, cancel := context.WithTimeout(ctx, r.probeLimit)
	defer cancel()
	result := make(chan EngineInventory, 1)
	go func() {
		inventory := probe.Probe(probeCtx)
		r.finishProbe(id)
		result <- inventory
	}()
	select {
	case inventory := <-result:
		return inventory
	case <-probeCtx.Done():
		// The adapter can only leave one background call in flight. Subsequent
		// refreshes report that fact instead of accumulating another stuck
		// goroutine every monitor interval.
		return unavailableEngine(id, time.Now().UTC(), "runtime probe timed out")
	}
}

func (r *EngineRegistry) beginProbe(id EngineID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inFlight[id] {
		return false
	}
	r.inFlight[id] = true
	return true
}

func (r *EngineRegistry) finishProbe(id EngineID) {
	r.mu.Lock()
	delete(r.inFlight, id)
	r.mu.Unlock()
}

func (r *EngineRegistry) List() []EngineInventory {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inventories := make([]EngineInventory, 0, len(r.inventory))
	for _, inventory := range r.inventory {
		inventories = append(inventories, cloneEngineInventory(inventory))
	}
	sort.Slice(inventories, func(i, j int) bool {
		return enginePriority(inventories[i].EngineID) < enginePriority(inventories[j].EngineID)
	})
	return inventories
}

func enginePriority(id EngineID) int {
	switch id {
	case EngineDocker:
		return 0
	case EnginePodman:
		return 1
	case EngineAppleContainer:
		return 2
	default:
		return 10
	}
}

func cloneEngineInventory(inventory EngineInventory) EngineInventory {
	inventory.Interfaces = append([]string(nil), inventory.Interfaces...)
	inventory.Capabilities = append([]string(nil), inventory.Capabilities...)
	inventory.Limitations = append([]string(nil), inventory.Limitations...)
	return inventory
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

func commandError(output []byte, err error) string {
	// Engine probe output can contain socket addresses, paths, local user names,
	// or registry endpoints. EngineInventory is part of the durable public
	// Computer record, so persist a diagnostic category rather than raw CLI
	// output. Lifecycle operation errors remain local to their operation path.
	details := strings.ToLower(string(output))
	switch {
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(details, "deadline exceeded"):
		return "runtime probe timed out"
	case errors.Is(err, exec.ErrNotFound), strings.Contains(details, "command not found"), strings.Contains(details, "executable file not found"):
		return "runtime command is not installed"
	case strings.Contains(details, "cannot connect"), strings.Contains(details, "connection refused"), strings.Contains(details, "connection reset"), strings.Contains(details, "connection is unavailable"):
		return "runtime connection is unavailable"
	case strings.Contains(details, "permission denied"), strings.Contains(details, "operation not permitted"):
		return "runtime command permission was denied"
	default:
		return "runtime probe failed"
	}
}

func normalizeVersionOutput(value string) string {
	fields := strings.Fields(strings.TrimSpace(value))
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}
