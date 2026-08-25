package runtime

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	ociProtocol "github.com/akive/xallet/backend/protocol/oci"
	"github.com/akive/xallet/backend/sdk/ociprobe"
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

	value := ociprobe.New(ociprobe.Config{Runner: p.runner}).Observe(probeCtx, string(p.id), engineBinary(p.id))
	return engineInventoryFromObservation(value)
}

func engineBinary(id EngineID) string {
	switch id {
	case EngineDocker:
		return "docker"
	case EnginePodman:
		return "podman"
	case EngineAppleContainer:
		return "container"
	default:
		return ""
	}
}

func engineInventoryFromObservation(value ociProtocol.EngineObservation) EngineInventory {
	return EngineInventory{
		EngineID: EngineID(value.EngineID), Available: value.Available, Health: value.Health,
		Version: value.Version, Platform: value.Platform, Rootless: value.Rootless,
		Interfaces: append([]string{}, value.Interfaces...), Capabilities: append([]string{}, value.Capabilities...),
		Limitations: append([]string{}, value.Limitations...), Error: value.Error, ObservedAt: value.ObservedAt,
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
