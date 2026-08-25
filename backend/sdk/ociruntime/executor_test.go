package ociruntime

import (
	"context"
	"strings"
	"testing"

	ociProtocol "github.com/akive/xallet/backend/protocol/oci"
)

type recordingRunner struct {
	calls       []string
	environment map[string]string
	input       []byte
}

func (r *recordingRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, binary+" "+strings.Join(args, " "))
	if len(args) > 0 && args[0] == "create" {
		return []byte("aabbccddeeff001122334455\n"), nil
	}
	return []byte("ok"), nil
}

func (r *recordingRunner) RunEnvironment(_ context.Context, environment map[string]string, binary string, args ...string) ([]byte, error) {
	r.environment = map[string]string{}
	for key, value := range environment {
		r.environment[key] = value
	}
	return r.Run(context.Background(), binary, args...)
}

func (r *recordingRunner) RunInput(_ context.Context, input []byte, binary string, args ...string) ([]byte, error) {
	r.input = append([]byte(nil), input...)
	return r.Run(context.Background(), binary, args...)
}

func TestExecutorCreatesContainerWithSecretBoundary(t *testing.T) {
	runner := &recordingRunner{}
	executor := New(Config{Runner: runner})
	request := ociProtocol.NewRequest("create-1", "docker", ociProtocol.OperationCreate)
	request.ContainerID = "container:xallet/load/demo"
	request.Instance = &ociProtocol.InstanceSpec{
		Name: "xallet-api-1", ApplicationID: "demo", ServiceID: "api", Image: "example/api:1",
		Environment:           map[string]string{"B": "two", "A": "one"},
		SecretEnvironmentKeys: []string{"API_TOKEN"},
		Endpoints:             map[string]ociProtocol.EndpointSpec{"api": {Target: 8080, Published: 18080}},
		Health:                &ociProtocol.HealthSpec{Command: []string{"true"}},
	}
	response, err := executor.Execute(context.Background(), request, "docker", map[string]string{"API_TOKEN": "private-value"})
	if err != nil {
		t.Fatal(err)
	}
	if response.Instance == nil || response.Instance.ID != "aabbccddeeff001122334455" {
		t.Fatalf("unexpected instance response: %+v", response.Instance)
	}
	if len(runner.environment) != 1 || runner.environment["API_TOKEN"] != "private-value" {
		t.Fatalf("secret was not passed through the child environment: %#v", runner.environment)
	}
	call := runner.calls[0]
	if !strings.Contains(call, "--env API_TOKEN") || strings.Contains(call, "private-value") {
		t.Fatalf("secret boundary was not preserved: %s", call)
	}
	if !strings.Contains(call, "--label co.xallet.application=demo --label co.xallet.managed=true --label co.xallet.container=container:xallet/load/demo --label co.xallet.service=api") {
		t.Fatalf("unexpected managed labels: %s", call)
	}
}

func TestExecutorUsesEngineSpecificCommands(t *testing.T) {
	runner := &recordingRunner{}
	executor := New(Config{Runner: runner})
	request := ociProtocol.NewRequest("pull-1", "apple-container", ociProtocol.OperationPull)
	request.Image, request.Platform = "example/db:1", "linux/arm64"
	if _, err := executor.Execute(context.Background(), request, "container", nil); err != nil {
		t.Fatal(err)
	}
	if got := runner.calls[0]; got != "container image pull --progress plain --platform linux/arm64 example/db:1" {
		t.Fatalf("unexpected Apple Container command: %s", got)
	}
}
