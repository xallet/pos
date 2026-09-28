package ocimanager

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	packageprotocol "github.com/xallet/xallet/protocol"
	ociProtocol "github.com/xallet/xallet/protocol/oci"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	secretprotocol "github.com/xallet/xallet/protocol/secretdelivery"
)

type recordingRunner struct {
	calls       []string
	secretEnv   map[string]string
	input       []byte
	inspectBody []byte
}

type probeRunner struct{}

type recordingSecretResolver struct {
	values map[string]string
	calls  []secretprotocol.Reference
}

func (r *recordingSecretResolver) Resolve(_ context.Context, reference secretprotocol.Reference) (string, error) {
	r.calls = append(r.calls, reference)
	return r.values[reference.Handle], nil
}

func (probeRunner) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "version" {
		return []byte("27.1.2\n"), nil
	}
	return []byte(`{"OSType":"linux","Architecture":"amd64","SecurityOptions":["name=rootless"],"Runtimes":{"nvidia":{}}}`), nil
}

func (probeRunner) RunInput(context.Context, []byte, string, ...string) ([]byte, error) {
	return nil, nil
}

func (probeRunner) RunEnvironment(context.Context, map[string]string, string, ...string) ([]byte, error) {
	return nil, nil
}

func (r *recordingRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, binary+" "+strings.Join(args, " "))
	if len(args) > 0 && args[0] == "inspect" && len(r.inspectBody) > 0 {
		return r.inspectBody, nil
	}
	if len(args) > 0 && args[0] == "create" {
		return []byte("0123456789abcdef0123456789abcdef0123456789abcdef"), nil
	}
	return []byte("ok"), nil
}

func (r *recordingRunner) RunInput(ctx context.Context, input []byte, binary string, args ...string) ([]byte, error) {
	r.input = append([]byte(nil), input...)
	return r.Run(ctx, binary, args...)
}

func (r *recordingRunner) RunEnvironment(ctx context.Context, environment map[string]string, binary string, args ...string) ([]byte, error) {
	r.secretEnv = map[string]string{}
	for key, value := range environment {
		r.secretEnv[key] = value
	}
	return r.Run(ctx, binary, args...)
}

func TestHandlerDescriptorAndTypedCreateResponse(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{Runner: runner, BinaryFor: func(string) string { return "docker" }})

	handshake := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "handshake", Operation: pluginprotocol.OperationHandshake,
	})
	if !handshake.OK || handshake.Plugin == nil || handshake.Plugin.ID != DefaultPluginID || handshake.Plugin.Kinds[0] != pluginprotocol.KindManager {
		t.Fatalf("unexpected handshake: %#v", handshake)
	}

	input := ociProtocol.NewRequest("create-1", "docker", ociProtocol.OperationCreate)
	input.Instance = &ociProtocol.InstanceSpec{
		Name: "web", Image: "example/web:latest", SecretEnvironmentKeys: []string{"API_TOKEN"},
	}
	payload, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "apply-1", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager, Intent: payload,
	})
	if !response.OK || response.Result == nil || len(response.Result.Payload) == 0 {
		t.Fatalf("unexpected create response: %#v", response)
	}
	var output ociProtocol.Response
	if err := json.Unmarshal(response.Result.Payload, &output); err != nil {
		t.Fatalf("decode typed response: %v", err)
	}
	if output.Instance == nil || output.Instance.ID == "" || output.Instance.EngineID != "docker" {
		t.Fatalf("unexpected Container response: %+v", output)
	}
	if len(runner.calls) != 1 || !strings.Contains(runner.calls[0], "--env API_TOKEN") {
		t.Fatalf("secret environment name was not passed safely: %v", runner.calls)
	}
	if strings.Contains(runner.calls[0], "do-not-log") {
		t.Fatal("secret value leaked into command arguments")
	}
}

func TestHandlerUsesSelectedPackageIdentity(t *testing.T) {
	handler := NewHandler(Config{PluginID: "xallet.io/custom-oci", Version: "2.0.0", Runner: &recordingRunner{}})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "handshake", Operation: pluginprotocol.OperationHandshake,
	})
	if !response.OK || response.Plugin == nil || response.Plugin.ID != "xallet.io/custom-oci" || response.Plugin.Version != "2.0.0" {
		t.Fatalf("OCI Manager did not report selected Package identity: %#v", response)
	}
}

func TestHandlerResolvesOpaqueRuntimeSecretDeliveryOnlyWithDeclaredReference(t *testing.T) {
	runner := &recordingRunner{}
	resolver := &recordingSecretResolver{values: map[string]string{"opaque-handle": "do-not-log"}}
	handler := NewHandler(Config{Runner: runner, BinaryFor: func(string) string { return "docker" }, SecretResolver: resolver})
	input := ociProtocol.NewRequest("create-secret", "docker", ociProtocol.OperationCreate)
	input.Instance = &ociProtocol.InstanceSpec{
		Name: "web", Image: "example/web:latest", SecretEnvironmentKeys: []string{"API_TOKEN"},
	}
	input.SecretDeliveries = []secretprotocol.Reference{{EnvironmentKey: "API_TOKEN", Handle: "opaque-handle"}}
	payload, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "apply-secret", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager,
		SecretRefs: []packageprotocol.SecretReference{{
			Name: secretprotocol.ReferenceName, Capability: secretprotocol.Capability,
		}},
		Intent: payload,
	})
	if !response.OK {
		t.Fatalf("opaque secret delivery was rejected: %#v", response)
	}
	if len(resolver.calls) != 1 || resolver.calls[0].Handle != "opaque-handle" {
		t.Fatalf("Manager did not resolve exactly the opaque handle: %+v", resolver.calls)
	}
	if runner.secretEnv["API_TOKEN"] != "do-not-log" {
		t.Fatalf("secret was not delivered only to native command environment: %+v", runner.secretEnv)
	}
	if strings.Contains(strings.Join(runner.calls, " "), "do-not-log") {
		t.Fatal("resolved secret leaked into OCI command arguments")
	}
}

func TestHandlerRejectsRuntimeSecretDeliveryWithoutDeclaredReference(t *testing.T) {
	runner := &recordingRunner{}
	resolver := &recordingSecretResolver{values: map[string]string{"opaque-handle": "do-not-log"}}
	handler := NewHandler(Config{Runner: runner, BinaryFor: func(string) string { return "docker" }, SecretResolver: resolver})
	input := ociProtocol.NewRequest("create-secret", "docker", ociProtocol.OperationCreate)
	input.Instance = &ociProtocol.InstanceSpec{Name: "web", Image: "example/web:latest", SecretEnvironmentKeys: []string{"API_TOKEN"}}
	input.SecretDeliveries = []secretprotocol.Reference{{EnvironmentKey: "API_TOKEN", Handle: "opaque-handle"}}
	payload, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "apply-secret", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager, Intent: payload,
	})
	if response.OK || len(resolver.calls) != 0 || len(runner.calls) != 0 {
		t.Fatalf("undeclared runtime delivery reached the Manager: response=%#v resolver=%+v runner=%+v", response, resolver.calls, runner.calls)
	}
}

func TestHandlerRejectsContainerIdentityMismatch(t *testing.T) {
	handler := NewHandler(Config{Runner: &recordingRunner{}, BinaryFor: func(string) string { return "docker" }})
	input := ociProtocol.NewRequest("inspect-1", "docker", ociProtocol.OperationInspect)
	input.ContainerID = "container:xallet/load/one"
	payload, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "inspect-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager,
		ContainerID: "container:xallet/load/two", Intent: payload,
	})
	if response.OK {
		t.Fatal("expected mismatched Container identity to be rejected")
	}
}

func TestHandlerTypedEngineProbeResponse(t *testing.T) {
	handler := NewHandler(Config{Runner: probeRunner{}, BinaryFor: func(string) string { return "docker" }})
	response := invokeOCIRequest(handler, pluginprotocol.OperationObserve, ociProtocol.NewRequest("probe-1", "docker", ociProtocol.OperationProbe))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected probe response: %#v", response)
	}
	var output ociProtocol.Response
	if err := json.Unmarshal(response.Result.Payload, &output); err != nil {
		t.Fatalf("decode probe response: %v", err)
	}
	if output.Engine == nil || !output.Engine.Available || output.Engine.Version != "27.1.2" || output.Engine.Platform != "linux/amd64" || !output.Engine.Rootless {
		t.Fatalf("unexpected typed engine observation: %+v", output.Engine)
	}
}

func TestHandlerInspectProjectsSafeState(t *testing.T) {
	runner := &recordingRunner{inspectBody: []byte(`{"Running":true,"Health":{"Status":"healthy"}}`)}
	handler := NewHandler(Config{Runner: runner, BinaryFor: func(string) string { return "docker" }})
	input := ociProtocol.NewRequest("inspect-1", "docker", ociProtocol.OperationInspect)
	input.InstanceID = "container-id"
	payload, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "observe-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager, Intent: payload,
	})
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected inspect response: %#v", response)
	}
	var output ociProtocol.Response
	if err := json.Unmarshal(response.Result.Payload, &output); err != nil {
		t.Fatalf("decode inspect response: %v", err)
	}
	if output.State == nil || !output.State.Exists || !output.State.Running || !output.State.Healthy {
		t.Fatalf("unexpected inspected state: %+v", output.State)
	}
}

func TestHandlerOwnsNetworkVolumeAndInventoryCommands(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{Runner: runner, BinaryFor: func(string) string { return "docker" }})

	network := ociProtocol.NewRequest("network-1", "docker", ociProtocol.OperationEnsureNetwork)
	network.Name = "xallet-net"
	network.NetworkSpec = &ociProtocol.NetworkSpec{Driver: "bridge", Internal: true, Labels: map[string]string{"xallet.core": "net"}}
	response := invokeOCIRequest(handler, pluginprotocol.OperationApply, network)
	if !response.OK || !strings.Contains(runner.calls[len(runner.calls)-1], "network inspect xallet-net") {
		t.Fatalf("unexpected network response: %#v calls=%v", response, runner.calls)
	}

	volume := ociProtocol.NewRequest("volume-1", "docker", ociProtocol.OperationEnsureVolume)
	volume.Name, volume.Labels = "xallet-data", map[string]string{"xallet.core": "data"}
	response = invokeOCIRequest(handler, pluginprotocol.OperationApply, volume)
	if !response.OK || !strings.Contains(runner.calls[len(runner.calls)-1], "volume inspect xallet-data") {
		t.Fatalf("unexpected volume response: %#v calls=%v", response, runner.calls)
	}

	list := ociProtocol.NewRequest("list-1", "docker", ociProtocol.OperationListContainers)
	response = invokeOCIRequest(handler, pluginprotocol.OperationObserve, list)
	if !response.OK {
		t.Fatalf("unexpected list response: %#v", response)
	}
	var listOutput ociProtocol.Response
	if err := json.Unmarshal(response.Result.Payload, &listOutput); err != nil || len(listOutput.Items) != 1 || listOutput.Items[0] != "ok" {
		t.Fatalf("unexpected list payload: %+v err=%v", listOutput, err)
	}
}

func TestHandlerRegistryLoginKeepsPasswordOutOfArguments(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{Runner: runner, BinaryFor: func(string) string { return "docker" }})
	const passwordKey = "XALLET_TEST_OCI_PASSWORD"
	t.Setenv(passwordKey, "do-not-log")
	input := ociProtocol.NewRequest("login-1", "docker", ociProtocol.OperationLogin)
	input.Registry, input.Username, input.PasswordEnvironmentKey = "registry.example", "alice", passwordKey
	response := invokeOCIRequest(handler, pluginprotocol.OperationApply, input)
	if !response.OK || string(runner.input) != "do-not-log" {
		t.Fatalf("registry login did not use host-only password input: %#v input=%q", response, runner.input)
	}
	if strings.Contains(runner.calls[len(runner.calls)-1], "do-not-log") {
		t.Fatal("registry password leaked into command arguments")
	}
}

func invokeOCIRequest(handler Handler, operation string, input ociProtocol.Request) pluginprotocol.Response {
	payload, _ := json.Marshal(input)
	return handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: input.RequestID + ":plugin", Operation: operation,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager, Intent: payload,
	})
}
