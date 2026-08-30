package hostbroker

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type denyingEnforcer struct{}

func (denyingEnforcer) Enforce(_ context.Context, request hostprotocol.EnforcementRequest) hostprotocol.EnforcementDecision {
	return hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Capability: request.Capability,
		Allowed: false, Code: "host.capability.denied", Reason: "Host policy denied the capability", EnforcedAt: time.Now().UTC(),
	}
}

func TestHandlerEnforcesAuthorizedHostCapability(t *testing.T) {
	handler := NewHandler(Config{})
	request := pluginRequest(t, authorizedHostRequest())
	response := handler.Handle(request)
	if !response.OK || response.Result == nil || response.Result.Status != "allowed" {
		t.Fatalf("unexpected response: %+v", response)
	}
	var decision hostprotocol.EnforcementDecision
	if err := json.Unmarshal(response.Result.Payload, &decision); err != nil || !decision.Allowed {
		t.Fatalf("decision: %+v err=%v", decision, err)
	}
}

func TestHandlerRejectsMismatchedAuthorizationBeforeEnforcer(t *testing.T) {
	handler := NewHandler(Config{})
	request := authorizedHostRequest()
	request.Authorization.WorkerID = "worker:other"
	response := handler.Handle(pluginRequest(t, request))
	if response.OK || response.Error == "" {
		t.Fatalf("expected identity mismatch to fail: %+v", response)
	}
}

func TestHandlerReturnsPlatformDenial(t *testing.T) {
	handler := NewHandler(Config{Enforcer: denyingEnforcer{}})
	response := handler.Handle(pluginRequest(t, authorizedHostRequest()))
	if !response.OK || response.Result == nil || response.Result.Status != "denied" {
		t.Fatalf("unexpected denial response: %+v", response)
	}
}

func TestPlatformInspectorDeniesUnavailableExecutable(t *testing.T) {
	request := authorizedHostRequest()
	request.Process.Command = "xallet-command-that-does-not-exist"
	response := NewHandler(Config{}).Handle(pluginRequest(t, request))
	if !response.OK || response.Result == nil || response.Result.Status != "denied" {
		t.Fatalf("unavailable executable was not denied: %+v", response)
	}
	var decision hostprotocol.EnforcementDecision
	if err := json.Unmarshal(response.Result.Payload, &decision); err != nil {
		t.Fatal(err)
	}
	if decision.Code != "host.process.executable_unavailable" || decision.Permit != nil {
		t.Fatalf("unexpected unavailable-executable decision: %+v", decision)
	}
}

func authorizedHostRequest() hostprotocol.EnforcementRequest {
	return hostprotocol.EnforcementRequest{
		Protocol: hostprotocol.Version, RequestID: "host:one", Operation: hostprotocol.OperationEnforce,
		Capability: hostprotocol.CapabilityProcessSpawn, PackageID: "xallet.io/process-runner", NodeID: "node:main",
		WorkerID: "worker:one", PocketID: "pocket:one", ItemID: "worker", LoadID: "load:one",
		Process: &hostprotocol.ProcessIntent{Command: testExecutable()},
		Authorization: packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: "host:one", Decision: packageprotocol.AuthorizationApproved,
			Action: "apply", Capability: "worker.apply", PackageID: "xallet.io/process-runner", NodeID: "node:main",
			WorkerID: "worker:one", PocketID: "pocket:one", ItemID: "worker", ApprovalID: "approval:one",
			CapabilityContext: []string{string(hostprotocol.CapabilityProcessSpawn)},
		},
	}
}

func testExecutable() string {
	value, err := os.Executable()
	if err != nil {
		panic(err)
	}
	return value
}

func pluginRequest(t *testing.T, request hostprotocol.EnforcementRequest) pluginprotocol.Request {
	t.Helper()
	payload, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	return pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: request.RequestID + ":apply", Operation: pluginprotocol.OperationApply,
		Surface: pluginprotocol.SurfaceAction, Plugin: DefaultPluginID, PackageID: DefaultPluginID,
		Kind: pluginprotocol.KindOrganizer, Intent: payload,
	}
}
