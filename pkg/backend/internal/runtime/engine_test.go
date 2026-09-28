package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type probeResult struct {
	output string
	err    error
}

type fakeProbeRunner struct {
	results map[string]probeResult
}

func (f fakeProbeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	result, ok := f.results[key]
	if !ok {
		return nil, errors.New("unexpected probe command: " + key)
	}
	return []byte(result.output), result.err
}

type blockingProbeRunner struct{}

func (blockingProbeRunner) Run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

type nonCooperativeEngineProbe struct {
	id       EngineID
	release  <-chan struct{}
	finished chan<- struct{}
}

func (p nonCooperativeEngineProbe) ID() EngineID { return p.id }

func (p nonCooperativeEngineProbe) Probe(context.Context) EngineInventory {
	<-p.release
	if p.finished != nil {
		p.finished <- struct{}{}
	}
	return EngineInventory{EngineID: p.id, Available: true, Health: "healthy"}
}

func TestCLIEngineProbeAppliesItsOwnDeadline(t *testing.T) {
	probe := NewCLIEngineProbe(EnginePodman, blockingProbeRunner{})
	probe.probeTimeout = time.Millisecond

	inventory := probe.Probe(context.Background())
	if inventory.Available {
		t.Fatal("expected timed-out probe to report an unavailable engine")
	}
	if inventory.Error != "runtime probe timed out" {
		t.Fatalf("expected redacted timeout error, got %q", inventory.Error)
	}
}

func TestEngineRequiresExplicitHealthyObservationForPlacement(t *testing.T) {
	for _, inventory := range []EngineInventory{
		{EngineID: EngineDocker, Available: true},
		{EngineID: EngineDocker, Available: true, Health: "unknown"},
		{EngineID: EngineDocker, Available: true, Health: "degraded"},
	} {
		if engineReadyForPlacement(inventory) {
			t.Fatalf("engine %+v must not be placement-ready", inventory)
		}
	}
	if !engineReadyForPlacement(EngineInventory{EngineID: EngineDocker, Available: true, Health: "healthy"}) {
		t.Fatal("explicitly healthy engine must be placement-ready")
	}
}

func TestEngineRegistryDoesNotBlockOnNonCooperativeProbe(t *testing.T) {
	release := make(chan struct{})
	finished := make(chan struct{}, 1)
	registry := NewEngineRegistry(nonCooperativeEngineProbe{id: EnginePodman, release: release, finished: finished})
	registry.probeLimit = time.Millisecond

	inventories := registry.ProbeAll(context.Background())
	if len(inventories) != 1 || inventories[0].EngineID != EnginePodman || inventories[0].Available || inventories[0].Health != "unavailable" || inventories[0].Error != "runtime probe timed out" {
		t.Fatalf("non-cooperative probe must become a bounded unavailable observation: %+v", inventories)
	}
	again := registry.ProbeAll(context.Background())
	if len(again) != 1 || again[0].Error != "runtime probe is still running" {
		t.Fatalf("non-cooperative probe must remain single-flight: %+v", again)
	}
	close(release)
	select {
	case <-finished:
		// Ensure the test does not leave a background probe behind.
	case <-time.After(time.Second):
		t.Fatal("non-cooperative probe did not finish after release")
	}
}

func TestDockerProbeParsesInventory(t *testing.T) {
	runner := fakeProbeRunner{results: map[string]probeResult{
		"docker version --format {{.Server.Version}}": {
			output: "28.3.0\n",
		},
		"docker info --format {{json .}}": {
			output: `{"OSType":"linux","Architecture":"aarch64","SecurityOptions":["name=rootless"]}`,
		},
	}}

	inventory := NewCLIEngineProbe(EngineDocker, runner).Probe(context.Background())
	if !inventory.Available {
		t.Fatalf("expected docker available, got error %q", inventory.Error)
	}
	if inventory.Health != "healthy" || len(inventory.Interfaces) != 3 {
		t.Fatalf("expected healthy XRI/XNI/XSI provider descriptor, got health=%q interfaces=%v", inventory.Health, inventory.Interfaces)
	}
	if inventory.Version != "28.3.0" {
		t.Fatalf("expected docker version 28.3.0, got %q", inventory.Version)
	}
	if inventory.Platform != "linux/arm64" {
		t.Fatalf("expected normalized platform linux/arm64, got %q", inventory.Platform)
	}
	if !inventory.Rootless {
		t.Fatal("expected rootless docker inventory")
	}
	if !containsString(inventory.Capabilities, "platform.linux.arm64") {
		t.Fatalf("expected platform capability in %v", inventory.Capabilities)
	}
}

func TestDockerProbeReportsOnlyDiscoveredGPUCapability(t *testing.T) {
	for _, test := range []struct {
		name, info string
		wantGPU    bool
	}{
		{name: "nvidia runtime", info: `{"OSType":"linux","Architecture":"amd64","Runtimes":{"nvidia":{"path":"nvidia-container-runtime"}}}`, wantGPU: true},
		{name: "no gpu runtime", info: `{"OSType":"linux","Architecture":"amd64","Runtimes":{"runc":{"path":"runc"}}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := fakeProbeRunner{results: map[string]probeResult{
				"docker version --format {{.Server.Version}}": {output: "28.3.0\n"},
				"docker info --format {{json .}}":             {output: test.info},
			}}
			inventory := NewCLIEngineProbe(EngineDocker, runner).Probe(context.Background())
			if got := containsString(inventory.Capabilities, "device.gpu"); got != test.wantGPU {
				t.Fatalf("device.gpu capability = %t, want %t: %v", got, test.wantGPU, inventory.Capabilities)
			}
		})
	}
}

func TestPodmanProbeParsesInventory(t *testing.T) {
	runner := fakeProbeRunner{results: map[string]probeResult{
		"podman info --format json": {
			output: `{
				"host":{"arch":"amd64","os":"linux","security":{"rootless":true}},
				"version":{"Version":"5.6.1"}
			}`,
		},
	}}

	inventory := NewCLIEngineProbe(EnginePodman, runner).Probe(context.Background())
	if !inventory.Available {
		t.Fatalf("expected podman available, got error %q", inventory.Error)
	}
	if inventory.Version != "5.6.1" {
		t.Fatalf("expected podman version 5.6.1, got %q", inventory.Version)
	}
	if inventory.Platform != "linux/amd64" {
		t.Fatalf("expected platform linux/amd64, got %q", inventory.Platform)
	}
	if !inventory.Rootless {
		t.Fatal("expected rootless podman inventory")
	}
}

func TestFailedProbeReturnsUnavailableInventory(t *testing.T) {
	runner := fakeProbeRunner{results: map[string]probeResult{
		"docker version --format {{.Server.Version}}": {
			output: "cannot connect to docker daemon",
			err:    errors.New("exit status 1"),
		},
	}}

	inventory := NewCLIEngineProbe(EngineDocker, runner).Probe(context.Background())
	if inventory.Available {
		t.Fatal("expected docker unavailable")
	}
	if inventory.Health != "unavailable" || len(inventory.Interfaces) != 3 {
		t.Fatalf("expected unavailable provider descriptor, got health=%q interfaces=%v", inventory.Health, inventory.Interfaces)
	}
	if inventory.Error != "runtime connection is unavailable" {
		t.Fatalf("expected actionable probe error, got %q", inventory.Error)
	}
	if inventory.Capabilities == nil {
		t.Fatal("expected empty capabilities array, not null")
	}
}

func TestEngineProbeErrorDoesNotPersistEndpointOrPath(t *testing.T) {
	runner := fakeProbeRunner{results: map[string]probeResult{
		"podman info --format json": {
			output: "Cannot connect to Podman at tcp://127.0.0.1:57266 from /Users/example/.config/containers",
			err:    errors.New("exit status 125"),
		},
	}}
	inventory := NewCLIEngineProbe(EnginePodman, runner).Probe(context.Background())
	if inventory.Error != "runtime connection is unavailable" {
		t.Fatalf("unexpected redacted error %q", inventory.Error)
	}
	for _, privateValue := range []string{"127.0.0.1", "57266", "/Users/example"} {
		if strings.Contains(inventory.Error, privateValue) {
			t.Fatalf("engine error leaked %q: %q", privateValue, inventory.Error)
		}
	}
}
