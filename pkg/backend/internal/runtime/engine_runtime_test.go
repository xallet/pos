package runtime

import (
	"context"
	"strings"
	"testing"
)

type recordingCommandRunner struct {
	calls        []string
	environments []map[string]string
}

type fixedOutputCommandRunner struct {
	output string
}

type capabilityTestEngine struct {
	ContainerEngine
	caps []XRIOperation
}

func (e capabilityTestEngine) XRICapabilities() []XRIOperation {
	return append([]XRIOperation(nil), e.caps...)
}

func TestXRICapabilityValidationPreservesLegacyProviders(t *testing.T) {
	base := NewCLIContainerEngine(EngineDocker, &recordingCommandRunner{})
	limited := capabilityTestEngine{
		ContainerEngine: base,
		caps:            []XRIOperation{XRIOperationCreate, XRIOperationObserve},
	}
	if err := requireXRIOperation(limited, XRIOperationCreate); err != nil {
		t.Fatalf("expected supported XRI operation: %v", err)
	}
	if err := requireXRIOperation(limited, XRIOperationStart); err == nil {
		t.Fatal("expected unsupported XRI operation to be rejected")
	}
	if err := requireXRIOperation(base, XRIOperationStart); err != nil {
		t.Fatalf("legacy provider without capability metadata should remain usable: %v", err)
	}
}

func (r fixedOutputCommandRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte(r.output), nil
}

func (r *recordingCommandRunner) RunEnvironment(
	_ context.Context,
	environment map[string]string,
	name string,
	args ...string,
) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	r.environments = append(r.environments, cloneStringMap(environment))
	return []byte("ok"), nil
}

func (r *recordingCommandRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	return []byte("ok"), nil
}

func TestDockerContainerEngineUsesStructuredLifecycleCommands(t *testing.T) {
	runner := &recordingCommandRunner{}
	engine := NewCLIContainerEngine(EngineDocker, runner)
	instanceSpec := InstanceSpec{
		Name:          "xallet-demo-api-1",
		ApplicationID: "demo",
		ServiceID:     "api",
		Image:         "example/api:1",
		Platform:      "linux/arm64",
		Command:       []string{"serve", "--port", "8080"},
		Environment:   map[string]string{"ZED": "last", "ALPHA": "first"},
		Endpoints: map[string]EndpointSpec{
			"api": {Target: 8080, Published: 18080, Protocol: "http"},
		},
		Volumes: []VolumeSpec{
			{Source: "demo-data", Target: "/var/lib/demo"},
			{Source: "/tmp/demo-config", Target: "/etc/demo", Type: "bind", ReadOnly: true},
		},
		Networks:       []string{"xallet-demo"},
		NetworkAliases: []string{"api"},
		Resources: ResourceSpec{
			CPUs:      "1.5",
			Memory:    "512m",
			PIDsLimit: 256,
			GPUs:      []string{"device=0"},
		},
		Devices:    []DeviceSpec{{Source: "/dev/video0", Target: "/dev/video0", Permissions: "rw"}},
		Health:     &ContainerHealthSpec{Command: []string{"curl", "-f", "http://localhost:8080/health"}, IntervalSeconds: 10, TimeoutSeconds: 2, Retries: 3, StartPeriodSeconds: 5},
		User:       "1000:1000",
		WorkingDir: "/srv",
		ReadOnly:   true,
	}

	if err := engine.Build(context.Background(), instanceSpec.Image, ImageBuildSpec{
		Context: "/workspace/api",
		File:    "/workspace/api/Containerfile",
	}, instanceSpec.Platform); err != nil {
		t.Fatalf("build: %v", err)
	}
	if err := engine.Pull(context.Background(), instanceSpec.Image, instanceSpec.Platform); err != nil {
		t.Fatalf("pull: %v", err)
	}
	instance, err := engine.Create(context.Background(), instanceSpec)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := engine.Start(context.Background(), instance); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := engine.Inspect(context.Background(), instance); err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if _, err := engine.Logs(context.Background(), instance, 50); err != nil {
		t.Fatalf("logs: %v", err)
	}
	if err := engine.Stop(context.Background(), instance, 7); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := engine.Remove(context.Background(), instance); err != nil {
		t.Fatalf("remove: %v", err)
	}

	want := []string{
		"docker build --tag example/api:1 --label co.xallet.managed=true --file /workspace/api/Containerfile --platform linux/arm64 /workspace/api",
		"docker pull --platform linux/arm64 example/api:1",
		"docker create --name xallet-demo-api-1 --label co.xallet.application=demo --label co.xallet.managed=true --label co.xallet.service=api --platform linux/arm64 --env ALPHA=first --env ZED=last --publish 18080:8080 --volume /tmp/demo-config:/etc/demo:ro --volume demo-data:/var/lib/demo --network xallet-demo --network-alias api --cpus 1.5 --memory 512m --pids-limit 256 --gpus device=0 --device /dev/video0:/dev/video0:rw --health-cmd curl -f http://localhost:8080/health --health-interval 10s --health-timeout 2s --health-retries 3 --health-start-period 5s --user 1000:1000 --workdir /srv --read-only example/api:1 serve --port 8080",
		"docker start xallet-demo-api-1",
		"docker inspect --format {{json .State}} xallet-demo-api-1",
		"docker logs --tail 50 xallet-demo-api-1",
		"docker stop --time 7 xallet-demo-api-1",
		"docker rm xallet-demo-api-1",
	}
	if strings.Join(runner.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unexpected docker commands\nwant:\n%s\n\ngot:\n%s", strings.Join(want, "\n"), strings.Join(runner.calls, "\n"))
	}
}

func TestCLIContainerEnginePersistsDockerNativeCreateID(t *testing.T) {
	nativeID := "aabbccddeeff00112233445566778899"
	engine := NewCLIContainerEngine(EngineDocker, fixedOutputCommandRunner{output: nativeID + "\n"})
	instance, err := engine.Create(context.Background(), InstanceSpec{Name: "xallet-api-1", ApplicationID: "app", ServiceID: "api", Image: "example/api:1"})
	if err != nil || instance.ID != nativeID {
		t.Fatalf("Docker create must persist native engine id, instance=%+v err=%v", instance, err)
	}
	if fallback := createdContainerNativeID(EngineDocker, []byte("not-an-id"), "xallet-api-1"); fallback != "xallet-api-1" {
		t.Fatalf("non-native create output must retain generated name, got %q", fallback)
	}
}

func TestCLIContainerEngineListsUntruncatedNativeIDs(t *testing.T) {
	nativeID := "c4f1b0d8a7e6532b2c3a4d5e6f7081928374655647382910abcdef1234567890"
	runner := fakeProbeRunner{results: map[string]probeResult{
		"docker ps -a -q --no-trunc --filter label=co.xallet.managed=true": {output: nativeID + "\n"},
		"docker ps -a -q --no-trunc":                                       {output: nativeID + "\n"},
	}}
	engine := NewCLIContainerEngine(EngineDocker, runner)
	managed, err := engine.ListContainers(context.Background())
	if err != nil || len(managed) != 1 || managed[0] != nativeID {
		t.Fatalf("managed native IDs = %v, err=%v", managed, err)
	}
	observed, err := engine.ListObservedContainers(context.Background())
	if err != nil || len(observed) != 1 || observed[0] != nativeID {
		t.Fatalf("observed native IDs = %v, err=%v", observed, err)
	}
}

func TestCLIContainerEngineObservesNetworksAndVolumesWithoutPersistingNames(t *testing.T) {
	networkID := "c4f1b0d8a7e6532b2c3a4d5e6f7081928374655647382910abcdef1234567890"
	runner := fakeProbeRunner{results: map[string]probeResult{
		"docker network ls -q --no-trunc": {output: networkID + "\n"},
		"docker volume ls -q":             {output: "external-volume\n"},
	}}
	engine := NewCLIContainerEngine(EngineDocker, runner)
	networks, err := engine.ListObservedNetworks(context.Background())
	if err != nil || len(networks) != 1 || networks[0] != networkID {
		t.Fatalf("observed networks = %v, err=%v", networks, err)
	}
	volumes, err := engine.ListObservedVolumes(context.Background())
	if err != nil || len(volumes) != 1 || volumes[0] != "external-volume" {
		t.Fatalf("observed volumes = %v, err=%v", volumes, err)
	}
}

func TestPodmanContainerEngineUsesStructuredLifecycleCommands(t *testing.T) {
	runner := &recordingCommandRunner{}
	engine := NewCLIContainerEngine(EnginePodman, runner)
	spec := InstanceSpec{
		Name:          "xallet-demo-worker-1",
		ApplicationID: "demo",
		ServiceID:     "worker",
		Image:         "example/worker:1",
		ExtraHosts:    map[string]string{"api.demo.xt": "host-gateway"},
		Volumes:       []VolumeSpec{{Source: "/workspace/shared", Target: "/shared", Type: "bind"}},
	}
	instance, err := engine.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := engine.Start(context.Background(), instance); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := engine.Inspect(context.Background(), instance); err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if _, err := engine.Exec(context.Background(), instance, []string{"cat", "/shared/marker"}); err != nil {
		t.Fatalf("exec: %v", err)
	}

	want := []string{
		"podman create --name xallet-demo-worker-1 --label co.xallet.application=demo --label co.xallet.managed=true --label co.xallet.service=worker --add-host api.demo.xt:host-gateway --volume /workspace/shared:/shared example/worker:1",
		"podman start xallet-demo-worker-1",
		"podman inspect --format json xallet-demo-worker-1",
		"podman exec xallet-demo-worker-1 cat /shared/marker",
	}
	if strings.Join(runner.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unexpected podman commands\nwant:\n%s\n\ngot:\n%s", strings.Join(want, "\n"), strings.Join(runner.calls, "\n"))
	}
}

func TestPodmanContainerEngineParsesSpacedInspectJSON(t *testing.T) {
	engine := NewCLIContainerEngine(EnginePodman, fixedOutputCommandRunner{output: `[
  {"State": {"Status": "running", "Running": true, "Health": {"Status": "healthy"}}}
]`})
	state, err := engine.Inspect(context.Background(), EngineInstance{ID: "demo", EngineID: EnginePodman})
	if err != nil {
		t.Fatal(err)
	}
	if !state.Exists || !state.Running || !state.Healthy || state.Health != "healthy" {
		t.Fatalf("unexpected Podman state %+v", state)
	}
}

func TestAppleContainerEngineUsesCurrentLifecycleCommands(t *testing.T) {
	runner := &recordingCommandRunner{}
	engine := NewCLIContainerEngine(EngineAppleContainer, runner)
	spec := InstanceSpec{
		Name:          "xallet-demo-db-1",
		ApplicationID: "demo",
		ServiceID:     "database",
		Image:         "postgres:18",
		Platform:      "linux/arm64",
	}

	if err := engine.Pull(context.Background(), spec.Image, spec.Platform); err != nil {
		t.Fatalf("pull: %v", err)
	}
	instance, err := engine.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := engine.Logs(context.Background(), instance, 25); err != nil {
		t.Fatalf("logs: %v", err)
	}
	if err := engine.Remove(context.Background(), instance); err != nil {
		t.Fatalf("remove: %v", err)
	}

	if runner.calls[0] != "container image pull --progress plain --platform linux/arm64 postgres:18" {
		t.Fatalf("unexpected apple pull command %q", runner.calls[0])
	}
	if !strings.HasPrefix(runner.calls[1], "container create --name xallet-demo-db-1 ") {
		t.Fatalf("unexpected apple create command %q", runner.calls[1])
	}
	if runner.calls[2] != "container logs -n 25 xallet-demo-db-1" {
		t.Fatalf("unexpected apple logs command %q", runner.calls[2])
	}
	if runner.calls[3] != "container delete xallet-demo-db-1" {
		t.Fatalf("unexpected apple delete command %q", runner.calls[3])
	}
}

func TestContainerEngineBindsPrivateEndpointToLoopback(t *testing.T) {
	runner := &recordingCommandRunner{}
	engine := NewCLIContainerEngine(EngineDocker, runner)
	_, err := engine.Create(context.Background(), InstanceSpec{
		Name: "xallet-private-display-1", ApplicationID: "display", ServiceID: "surface",
		Image: "xallet/display-x11:local",
		Endpoints: map[string]EndpointSpec{
			"vnc": {Target: 5999, Published: 5999, Protocol: "tcp", Visibility: "private"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(runner.calls[0], "--publish 127.0.0.1:5999:5999") {
		t.Fatalf("private endpoint was not loopback-bound: %s", runner.calls[0])
	}
}

func TestContainerEngineInjectsSecretsWithoutCommandLineValues(t *testing.T) {
	runner := &recordingCommandRunner{}
	engine := NewCLIContainerEngine(EngineDocker, runner)
	_, err := engine.Create(context.Background(), InstanceSpec{
		Name:                 "xallet-secret-api-1",
		ApplicationID:        "secret",
		ServiceID:            "api",
		Image:                "example/api:1",
		SensitiveEnvironment: map[string]string{"API_TOKEN": "do-not-log-this"},
	})
	if err != nil {
		t.Fatalf("create with secret: %v", err)
	}
	if len(runner.environments) != 1 || runner.environments[0]["API_TOKEN"] != "do-not-log-this" {
		t.Fatalf("secret was not passed through the child process environment")
	}
	if strings.Contains(runner.calls[0], "do-not-log-this") {
		t.Fatalf("secret value leaked into command arguments: %s", runner.calls[0])
	}
	if !strings.Contains(runner.calls[0], "--env API_TOKEN") {
		t.Fatalf("container environment reference missing: %s", runner.calls[0])
	}
}
