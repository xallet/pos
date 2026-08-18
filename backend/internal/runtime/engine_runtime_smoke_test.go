package runtime

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDockerPodmanInteroperabilitySmoke exercises Xallet's real CLI adapters.
// It proves that load lifecycle is portable, named volumes remain isolated
// per engine, and a host bind path can bridge engines on the same Xallet host.
func TestDockerPodmanInteroperabilitySmoke(t *testing.T) {
	if os.Getenv("XALLET_DOCKER_PODMAN_SMOKE") != "1" {
		t.Skip("set XALLET_DOCKER_PODMAN_SMOKE=1 to run the Docker/Podman interoperability smoke test")
	}
	// This acceptance test only uses a public image.  Do not inherit a desktop
	// credential-helper configuration, which can otherwise block a noninteractive
	// test run on a Keychain prompt before the local image is even inspected.
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	image := strings.TrimSpace(os.Getenv("XALLET_OCI_SMOKE_IMAGE"))
	if image == "" {
		image = "docker.io/library/alpine:3.20"
	}
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	shared, err := os.MkdirTemp(root, ".xallet-oci-shared-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(shared) })
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	volumeName := "xallet-smoke-shared-" + suffix
	gateway := NewPocketGateway()
	gatewayPlan, err := gateway.Prepare(PocketPlan{
		PocketID: "docker-podman-smoke",
		Items: []PlannedItem{
			{ItemID: "docker", EngineID: EngineDocker, Replicas: 1},
			{ItemID: "podman", EngineID: EnginePodman, Replicas: 1},
		},
		Routes: []PlannedRoute{
			{FromService: "podman", ToService: "docker", Endpoint: "http", Protocol: "http", Hostname: "docker.smoke.xt"},
			{FromService: "docker", ToService: "podman", Endpoint: "http", Protocol: "http", Hostname: "podman.smoke.xt"},
		},
	})
	if err != nil {
		t.Fatalf("prepare Xallet gateway: %v", err)
	}
	t.Cleanup(func() { gateway.Stop("docker-podman-smoke") })

	type runningEngine struct {
		engine   *CLIContainerEngine
		instance EngineInstance
	}
	running := []runningEngine{}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Minute)
		defer cleanupCancel()
		for index := len(running) - 1; index >= 0; index-- {
			_ = running[index].engine.Stop(cleanupCtx, running[index].instance, 2)
			_ = running[index].engine.Remove(cleanupCtx, running[index].instance)
			_ = running[index].engine.RemoveVolume(cleanupCtx, volumeName)
		}
	})

	// Probe every required engine before doing a potentially slow image pull.
	// A missing or stopped second engine should make this acceptance test fail
	// immediately instead of needlessly changing the first engine.
	inventories := make(map[EngineID]EngineInventory, 2)
	for _, id := range []EngineID{EngineDocker, EnginePodman} {
		inventory := NewCLIEngineProbe(id, nil).Probe(ctx)
		if !inventory.Available {
			t.Fatalf("%s probe unavailable: %s", id, inventory.Error)
		}
		inventories[id] = inventory
	}

	for _, id := range []EngineID{EngineDocker, EnginePodman} {
		inventory := inventories[id]
		t.Logf("%s available: version=%s platform=%s rootless=%t", id, inventory.Version, inventory.Platform, inventory.Rootless)
		engine := NewCLIContainerEngine(id, nil)
		if os.Getenv("XALLET_OCI_SMOKE_SKIP_PULL") != "1" {
			if err := engine.Pull(ctx, image, "linux/arm64"); err != nil {
				t.Fatalf("%s pull: %v", id, err)
			}
		}
		if err := engine.EnsureVolume(ctx, volumeName, map[string]string{"co.xallet.smoke": "true"}); err != nil {
			t.Fatalf("%s ensure named volume: %v", id, err)
		}
		endpoints := gateway.Endpoints("docker-podman-smoke", string(id), 1, map[string]EndpointSpec{
			"http": {Target: 8080, Protocol: "http", Visibility: "application"},
		})
		instance, err := engine.Create(ctx, InstanceSpec{
			Name:          "xallet-smoke-" + string(id) + "-" + suffix,
			ApplicationID: "docker-podman-smoke",
			ServiceID:     string(id),
			Image:         image,
			Platform:      "linux/arm64",
			ExtraHosts: map[string]string{
				"docker.smoke.xt": "host-gateway",
				"podman.smoke.xt": "host-gateway",
			},
			Command:   []string{"sh", "-c", "echo xallet-" + string(id) + "-ready; while :; do printf 'HTTP/1.1 200 OK\\r\\nContent-Length: 7\\r\\nConnection: close\\r\\n\\r\\n" + string(id) + "\\n' | nc -l -p 8080; done"},
			Endpoints: endpoints,
			Volumes: []VolumeSpec{
				{Source: shared, Target: "/shared", Type: "bind"},
				{Source: volumeName, Target: "/engine-volume", Type: "named"},
			},
		})
		if err != nil {
			t.Fatalf("%s create: %v", id, err)
		}
		running = append(running, runningEngine{engine: engine, instance: instance})
		if err := engine.Start(ctx, instance); err != nil {
			t.Fatalf("%s start: %v", id, err)
		}
		state, err := engine.Inspect(ctx, instance)
		if err != nil || !state.Running {
			logs, logErr := engine.Logs(ctx, instance, 20)
			t.Fatalf("%s inspect: state=%+v err=%v logs=%q logErr=%v", id, state, err, logs, logErr)
		}
		logs, err := engine.Logs(ctx, instance, 20)
		if err != nil || !strings.Contains(logs, "xallet-"+string(id)+"-ready") {
			t.Fatalf("%s logs: %q err=%v", id, logs, err)
		}
	}

	docker, podman := running[0], running[1]
	if _, err := docker.engine.Exec(ctx, docker.instance, []string{"sh", "-c", "printf docker > /shared/docker.txt; printf docker > /engine-volume/docker.txt"}); err != nil {
		t.Fatalf("docker write: %v", err)
	}
	if output, err := podman.engine.Exec(ctx, podman.instance, []string{"cat", "/shared/docker.txt"}); err != nil || strings.TrimSpace(output) != "docker" {
		t.Fatalf("podman read Docker bind data: %q err=%v", output, err)
	}
	if _, err := podman.engine.Exec(ctx, podman.instance, []string{"sh", "-c", "test ! -e /engine-volume/docker.txt; printf podman > /shared/podman.txt; printf podman > /engine-volume/podman.txt"}); err != nil {
		t.Fatalf("podman named-volume isolation/write: %v", err)
	}
	if output, err := docker.engine.Exec(ctx, docker.instance, []string{"cat", "/shared/podman.txt"}); err != nil || strings.TrimSpace(output) != "podman" {
		t.Fatalf("docker read Podman bind data: %q err=%v", output, err)
	}
	if _, err := docker.engine.Exec(ctx, docker.instance, []string{"test", "!", "-e", "/engine-volume/podman.txt"}); err != nil {
		t.Fatalf("Docker and Podman unexpectedly shared a named volume: %v", err)
	}
	dockerURL := gatewayPlan.Routes[0].URL
	podmanURL := gatewayPlan.Routes[1].URL
	if output, err := podman.engine.Exec(ctx, podman.instance, []string{"wget", "-qO-", dockerURL}); err != nil || strings.TrimSpace(output) != "docker" {
		t.Fatalf("Podman reach Docker through host route: %q err=%v", output, err)
	}
	if output, err := docker.engine.Exec(ctx, docker.instance, []string{"wget", "-qO-", podmanURL}); err != nil || strings.TrimSpace(output) != "podman" {
		t.Fatalf("Docker reach Podman through host route: %q err=%v", output, err)
	}
}

// TestDockerManagedOCILoadAcceptance proves the full Xallet lifecycle against
// a real Docker daemon: Computer inventory, OCI foundation resolution,
// Supervisor → Pocket → XRI start, managed-container observation, and cleanup.
// It is opt-in because it creates one labelled container on the developer's
// Docker daemon. PullPolicy "never" keeps it offline and deterministic when
// the chosen image is already present.
func TestDockerManagedOCILoadAcceptance(t *testing.T) {
	if os.Getenv("XALLET_DOCKER_ACCEPTANCE") != "1" {
		t.Skip("set XALLET_DOCKER_ACCEPTANCE=1 to run the managed Docker OCI acceptance test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	image := strings.TrimSpace(os.Getenv("XALLET_DOCKER_ACCEPTANCE_IMAGE"))
	if image == "" {
		image = "redis:7-alpine"
	}
	dockerInventory := NewCLIEngineProbe(EngineDocker, nil).Probe(ctx)
	if !dockerInventory.Available || !engineReadyForPlacement(dockerInventory) {
		t.Fatalf("Docker must be ready for acceptance test: %+v", dockerInventory)
	}

	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.ControlPlane().Close() })
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-acceptance", DisplayName: "OCI acceptance"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory([]EngineInventory{dockerInventory})
	if err != nil {
		t.Fatalf("publish Computer inventory: %v", err)
	}
	if !inventory.Computer.Health.PlacementReady {
		t.Fatalf("fresh Docker Computer must be placement-ready: %+v", inventory.Computer.Health)
	}
	docker := NewCLIContainerEngine(EngineDocker, nil)
	containers := NewContainerEngineRegistry(docker)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetOCIRuntime(NewEngineRegistry(staticEngineProbe{inventory: dockerInventory}), containers)
	load := Manifest{
		ID:        "docker-acceptance-" + fmt.Sprintf("%d", time.Now().UnixNano()),
		ServiceID: "xallet-acceptance-redis",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: image, PullPolicy: "never", Engine: EnginePlacement{Pin: EngineDocker},
		}}},
	}
	started := false
	t.Cleanup(func() {
		if started {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Minute)
			defer cleanupCancel()
			if _, stopErr := supervisor.Stop(cleanupCtx, load); stopErr != nil {
				t.Errorf("clean up managed Docker load: %v", stopErr)
			}
		}
	})
	state, err := supervisor.Start(ctx, load)
	if err != nil || state.Status != StatusRunning {
		t.Fatalf("start managed Docker load: state=%+v err=%v", state, err)
	}
	started = true
	runtime, err := store.GetPocketRuntime(load.ID)
	if err != nil || len(runtime.Loads) != 1 || runtime.Loads[0].EngineNativeID == "" {
		t.Fatalf("managed Pocket runtime must retain native container identity: runtime=%+v err=%v", runtime, err)
	}
	containerIDs, err := docker.ListContainers(ctx)
	if err != nil {
		t.Fatalf("list managed Docker containers: %v", err)
	}
	nativeID := ""
	for _, candidate := range containerIDs {
		if candidate == runtime.Loads[0].EngineNativeID {
			nativeID = candidate
			break
		}
	}
	if nativeID == "" {
		t.Fatalf("managed Docker container %q was not listed by XRI: %v", runtime.Loads[0].EngineNativeID, containerIDs)
	}
	externalName := "xallet-acceptance-external-" + fmt.Sprintf("%d", time.Now().UnixNano())
	externalOutput, err := exec.CommandContext(ctx, "docker", "create", "--name", externalName, image).Output()
	if err != nil {
		t.Fatalf("create external Docker container: %v", err)
	}
	externalNativeID := strings.TrimSpace(string(externalOutput))
	if externalNativeID == "" {
		t.Fatal("external Docker create returned no native ID")
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Minute)
		defer cleanupCancel()
		if output, removeErr := exec.CommandContext(cleanupCtx, "docker", "rm", "-f", externalNativeID).CombinedOutput(); removeErr != nil {
			t.Errorf("clean up external Docker container: %v (%s)", removeErr, strings.TrimSpace(string(output)))
		}
	})
	observed, err := control.ObserveLocalOCIResources(ctx, containers)
	if err != nil {
		t.Fatalf("observe managed container: %v", err)
	}
	observationID := managedContainerObservationID(EngineDocker, nativeID)
	found := false
	for _, object := range observed.Computer.Objects {
		if object.ID == observationID && object.Source == "xallet-runtime" && object.Ownership == "managed" {
			found = true
			break
		}
	}
	if !found || observed.Computer.Health.ManagedContainerCount < 1 {
		t.Fatalf("Computer monitor must observe the managed Docker container: %+v", observed.Computer)
	}
	externalObservationID := observedContainerObservationID(EngineDocker, externalNativeID)
	externalFound := false
	for _, object := range observed.Computer.Objects {
		if object.ID == externalObservationID && object.Source == "oci-runtime" && object.Ownership == "observed" {
			externalFound = true
			break
		}
	}
	if !externalFound || observed.Computer.Health.ExternalContainerCount < 1 {
		t.Fatalf("Computer monitor must observe external Docker containers without adopting them: %+v", observed.Computer)
	}
	resourceObservation := observed.Computer.OCIResourceObservation
	if !resourceObservation.Complete || !resourceObservation.ContainerComplete || !resourceObservation.NetworkComplete || !resourceObservation.VolumeComplete {
		t.Fatalf("Docker Computer monitor must complete Container, Network, and Volume observations: %+v", resourceObservation)
	}
	if _, err := supervisor.Stop(ctx, load); err != nil {
		t.Fatalf("stop managed Docker load: %v", err)
	}
	started = false
	observed, err = control.ObserveLocalOCIResources(ctx, containers)
	if err != nil {
		t.Fatalf("observe cleanup: %v", err)
	}
	for _, object := range observed.Computer.Objects {
		if object.ID == observationID {
			t.Fatalf("stopped managed Docker container remained in Computer monitor: %+v", object)
		}
	}
}
