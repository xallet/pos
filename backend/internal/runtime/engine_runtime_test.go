package runtime

import (
	"context"
	"strings"
	"testing"
)

type recordingCommandRunner struct {
	calls []string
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
		"docker pull --platform linux/arm64 example/api:1",
		"docker create --name xallet-demo-api-1 --label co.xallet.application=demo --label co.xallet.managed=true --label co.xallet.service=api --platform linux/arm64 --env ALPHA=first --env ZED=last example/api:1 serve --port 8080",
		"docker start xallet-demo-api-1",
		"docker logs --tail 50 xallet-demo-api-1",
		"docker stop --time 7 xallet-demo-api-1",
		"docker rm xallet-demo-api-1",
	}
	if strings.Join(runner.calls, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unexpected docker commands\nwant:\n%s\n\ngot:\n%s", strings.Join(want, "\n"), strings.Join(runner.calls, "\n"))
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
