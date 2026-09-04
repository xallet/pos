package environmentactivator

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	activationprotocol "github.com/akive/xallet/backend/protocol/activation"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type testRunner struct {
	installed                 bool
	ready                     bool
	activated                 bool
	activationDoesNotReadyYet bool
}

func (runner *testRunner) Run(_ context.Context, intent hostprotocol.ProcessIntent) error {
	switch filepath.Base(intent.Command) {
	case "detect":
		if runner.installed {
			return nil
		}
	case "ready":
		if runner.ready || (runner.activated && !runner.activationDoesNotReadyYet) {
			return nil
		}
	case "activate":
		runner.activated = true
		return nil
	}
	return errors.New("unavailable")
}

func testHandler(runner Runner) Handler {
	return NewHandler(Config{
		PluginID: "xallet.io/test-runtime", Runner: runner,
		Manifest: ManifestConfig{
			ProviderID: "xallet.io/test-runtime", RuntimeID: "docker", Priority: 10,
			Capabilities: []string{"runtime.oci", "runtime.oci.docker"},
			Detect:       Command{Command: "detect"}, Ready: Command{Command: "ready"}, Activate: Command{Command: "activate"},
			TimeoutSec: 1, PollMillis: 1,
		},
	})
}

func activationRequest(t *testing.T, operation activationprotocol.Operation) (pluginprotocol.Request, activationprotocol.Request) {
	t.Helper()
	input := activationprotocol.Request{Protocol: activationprotocol.Version, RequestID: "activation-1", Operation: operation, Capability: "runtime.oci", RuntimeID: "docker"}
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: input.RequestID, Operation: pluginOperation(operation),
		Plugin: "xallet.io/test-runtime", PackageID: "xallet.io/test-runtime", Kind: pluginprotocol.KindManager,
		NodeID: "node-1", WorkerID: "worker:activation:test", PocketID: "pocket-1", ItemID: "item-1", LoadID: "load:activation:test",
		Intent: payload,
	}, input
}

func TestObserveDistinguishesInstalledPackageFromReadyRuntime(t *testing.T) {
	handler := testHandler(&testRunner{installed: true})
	request, input := activationRequest(t, activationprotocol.OperationObserve)
	response := handler.Handle(request)
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected response: %+v", response)
	}
	var result activationprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &result); err != nil {
		t.Fatal(err)
	}
	if err := result.Validate(input); err != nil {
		t.Fatal(err)
	}
	if !result.Observation.Installed || result.Observation.Ready || result.Observation.Status != activationprotocol.StatusInstalled {
		t.Fatalf("unexpected observation: %+v", result.Observation)
	}
}

func TestPlanReturnsBoundedHostIntent(t *testing.T) {
	handler := testHandler(&testRunner{installed: true})
	request, input := activationRequest(t, activationprotocol.OperationPlan)
	response := handler.Handle(request)
	var result activationprotocol.Response
	if !response.OK || response.Result == nil || json.Unmarshal(response.Result.Payload, &result) != nil {
		t.Fatalf("unexpected response: %+v", response)
	}
	if err := result.Validate(input); err != nil {
		t.Fatal(err)
	}
	if result.Plan == nil || result.Plan.Process.Command != "activate" {
		t.Fatalf("unexpected plan: %+v", result.Plan)
	}
}

func TestActivateRequiresAndConsumesExactHostPermit(t *testing.T) {
	runner := &testRunner{installed: true}
	handler := testHandler(runner)
	request, _ := activationRequest(t, activationprotocol.OperationActivate)
	authorization := packageprotocol.AuthorizationContext{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: request.RequestID,
		Decision: packageprotocol.AuthorizationApproved, Action: pluginprotocol.OperationApply, Capability: "manager.apply",
		PackageID: request.PackageID, NodeID: request.NodeID, WorkerID: request.WorkerID,
		PocketID: request.PocketID, ItemID: request.ItemID,
		CapabilityContext: []string{"runtime.oci", string(hostprotocol.CapabilityProcessSpawn)},
	}
	request.Authorization = &authorization
	hostRequest := hostprotocol.EnforcementRequest{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Operation: hostprotocol.OperationEnforce,
		Capability: hostprotocol.CapabilityProcessSpawn, PackageID: request.PackageID, NodeID: request.NodeID,
		WorkerID: request.WorkerID, PocketID: request.PocketID, ItemID: request.ItemID, LoadID: request.LoadID,
		Authorization: authorization, Process: &hostprotocol.ProcessIntent{Command: "activate"},
	}
	permit, err := hostprotocol.NewCapabilityPermit(hostRequest, time.Now().UTC(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	permit.NativeTarget = "/private/activate"
	request.HostDecisions = []hostprotocol.EnforcementDecision{{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Capability: hostprotocol.CapabilityProcessSpawn,
		Allowed: true, Code: "test.allowed", Reason: "test permit", EnforcedAt: time.Now().UTC(), Permit: &permit,
	}}
	response := handler.Handle(request)
	if !response.OK || response.Result == nil || response.Result.Status != string(activationprotocol.StatusReady) {
		t.Fatalf("unexpected activation response: %+v", response)
	}
	if !runner.activated {
		t.Fatal("activation command was not executed")
	}
}

func TestActivateRejectsMissingHostPermit(t *testing.T) {
	handler := testHandler(&testRunner{installed: true})
	request, _ := activationRequest(t, activationprotocol.OperationActivate)
	response := handler.Handle(request)
	if response.OK {
		t.Fatalf("activation without authorization was accepted: %+v", response)
	}
}

func TestActivateReportsStillStartingWhenInvocationDeadlineIsShorter(t *testing.T) {
	runner := &testRunner{installed: true, activationDoesNotReadyYet: true}
	handler := testHandler(runner)
	request, _ := activationRequest(t, activationprotocol.OperationActivate)
	authorization := packageprotocol.AuthorizationContext{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: request.RequestID,
		Decision: packageprotocol.AuthorizationApproved, Action: pluginprotocol.OperationApply, Capability: "manager.apply",
		PackageID: request.PackageID, NodeID: request.NodeID, WorkerID: request.WorkerID,
		PocketID: request.PocketID, ItemID: request.ItemID,
		CapabilityContext: []string{"runtime.oci", string(hostprotocol.CapabilityProcessSpawn)},
	}
	request.Authorization = &authorization
	hostRequest := hostprotocol.EnforcementRequest{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Operation: hostprotocol.OperationEnforce,
		Capability: hostprotocol.CapabilityProcessSpawn, PackageID: request.PackageID, NodeID: request.NodeID,
		WorkerID: request.WorkerID, PocketID: request.PocketID, ItemID: request.ItemID, LoadID: request.LoadID,
		Authorization: authorization, Process: &hostprotocol.ProcessIntent{Command: "activate"},
	}
	permit, err := hostprotocol.NewCapabilityPermit(hostRequest, time.Now().UTC(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	permit.NativeTarget = "/private/activate"
	request.HostDecisions = []hostprotocol.EnforcementDecision{{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Capability: hostprotocol.CapabilityProcessSpawn,
		Allowed: true, Code: "test.allowed", Reason: "test permit", EnforcedAt: time.Now().UTC(), Permit: &permit,
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	response := handler.HandleContext(ctx, request)
	if !response.OK || response.Result == nil || response.Result.Status != string(activationprotocol.StatusActivating) {
		t.Fatalf("short reconciliation deadline was treated as provider failure: %+v", response)
	}
}
