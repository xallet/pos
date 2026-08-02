package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDockerPodmanInteroperabilitySmoke exercises Xallet's real CLI adapters.
// It proves that workload lifecycle is portable, named volumes remain isolated
// per engine, and a host bind path can bridge engines on the same Xallet host.
func TestDockerPodmanInteroperabilitySmoke(t *testing.T) {
	if os.Getenv("XALLET_DOCKER_PODMAN_SMOKE") != "1" {
		t.Skip("set XALLET_DOCKER_PODMAN_SMOKE=1 to run the Docker/Podman interoperability smoke test")
	}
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
	gateway := NewApplicationGateway()
	gatewayPlan, err := gateway.Prepare(ApplicationPlan{
		ApplicationID: "docker-podman-smoke",
		Services: []PlannedService{
			{ServiceID: "docker", EngineID: EngineDocker, Replicas: 1},
			{ServiceID: "podman", EngineID: EnginePodman, Replicas: 1},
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

	for _, id := range []EngineID{EngineDocker, EnginePodman} {
		inventory := NewCLIEngineProbe(id, nil).Probe(ctx)
		if !inventory.Available {
			t.Fatalf("%s probe unavailable: %s", id, inventory.Error)
		}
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
