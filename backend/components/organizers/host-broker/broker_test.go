package hostbroker

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type denyingEnforcer struct{}

type fixedProcessInspector struct {
	inspection ProcessInspection
}

func (inspector fixedProcessInspector) InspectProcess(context.Context, hostprotocol.ProcessIntent) ProcessInspection {
	return inspector.inspection
}

func (denyingEnforcer) Enforce(_ context.Context, request hostprotocol.EnforcementRequest) hostprotocol.EnforcementDecision {
	return hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Capability: request.Capability,
		Allowed: false, Code: "host.capability.denied", Reason: "Host policy denied the capability", EnforcedAt: time.Now().UTC(),
	}
}

func TestLocalEnforcerHandlesFilesystemNetworkDisplayAndPeripheralIntents(t *testing.T) {
	tests := []struct {
		name       string
		capability hostprotocol.Capability
		bind       func(*hostprotocol.EnforcementRequest)
	}{
		{name: "filesystem", capability: hostprotocol.CapabilityFilesystemWrite, bind: func(value *hostprotocol.EnforcementRequest) {
			value.Filesystem = &hostprotocol.FilesystemIntent{Operation: "create", Path: filepath.Join(t.TempDir(), "volume")}
		}},
		{name: "network", capability: hostprotocol.CapabilityNetworkConnect, bind: func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "connect", Protocol: "https", Host: "example.test", Port: 443}
		}},
		{name: "display", capability: hostprotocol.CapabilityDisplayCapture, bind: func(value *hostprotocol.EnforcementRequest) {
			value.Display = &hostprotocol.DisplayIntent{Operation: "capture", SurfaceID: "surface:one"}
		}},
		{name: "peripheral", capability: hostprotocol.CapabilityPeripheralAccess, bind: func(value *hostprotocol.EnforcementRequest) {
			value.Peripheral = &hostprotocol.PeripheralIntent{Operation: "access", Class: "camera"}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			request := authorizedHostRequest()
			request.Capability = testCase.capability
			request.Process = nil
			request.Authorization.CapabilityContext = []string{string(testCase.capability)}
			testCase.bind(&request)
			response := NewHandler(Config{}).Handle(pluginRequest(t, request))
			if !response.OK || response.Result == nil || response.Result.Status != "allowed" {
				t.Fatalf("typed Host intent was not allowed: %+v", response)
			}
		})
	}
}

func TestLocalEnforcerDeniesBroadNativeScopes(t *testing.T) {
	tests := []struct {
		name       string
		capability hostprotocol.Capability
		bind       func(*hostprotocol.EnforcementRequest)
	}{
		{name: "filesystem root", capability: hostprotocol.CapabilityFilesystemWrite, bind: func(value *hostprotocol.EnforcementRequest) {
			value.Filesystem = &hostprotocol.FilesystemIntent{Operation: "remove", Path: string(filepath.Separator)}
		}},
		{name: "network wildcard", capability: hostprotocol.CapabilityNetworkConnect, bind: func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "connect", Protocol: "tcp", Host: "0.0.0.0", Port: 8080}
		}},
		{name: "network wildcard listener", capability: hostprotocol.CapabilityNetworkListen, bind: func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: 8080}
		}},
		{name: "peripheral all", capability: hostprotocol.CapabilityPeripheralAccess, bind: func(value *hostprotocol.EnforcementRequest) {
			value.Peripheral = &hostprotocol.PeripheralIntent{Operation: "access", Class: "all"}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			request := authorizedHostRequest()
			request.Capability = testCase.capability
			request.Process = nil
			request.Authorization.CapabilityContext = []string{string(testCase.capability)}
			testCase.bind(&request)
			response := NewHandler(Config{}).Handle(pluginRequest(t, request))
			if !response.OK || response.Result == nil || response.Result.Status != "denied" {
				t.Fatalf("broad Host intent was not denied: %+v", response)
			}
		})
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
	if decision.Permit == nil || decision.Permit.NativeTarget == "" {
		t.Fatalf("allowed process decision did not bind a canonical executable: %+v", decision)
	}
}

func TestProcessPermitIncludesPlatformEnforcementDecision(t *testing.T) {
	response := NewHandler(Config{}).Handle(pluginRequest(t, authorizedHostRequest()))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected response: %+v", response)
	}
	var decision hostprotocol.EnforcementDecision
	if err := json.Unmarshal(response.Result.Payload, &decision); err != nil {
		t.Fatal(err)
	}
	if decision.Permit == nil || decision.Permit.ProcessEnforcement == nil {
		t.Fatalf("process permit did not describe its enforcement boundary: %+v", decision)
	}
	if err := decision.Permit.ProcessEnforcement.Validate(); err != nil {
		t.Fatalf("invalid process enforcement descriptor: %v", err)
	}
}

func TestLocalEnforcerCanFailClosedWithoutOSIsolation(t *testing.T) {
	request := authorizedHostRequest()
	response := NewHandler(Config{Enforcer: LocalEnforcer{
		Inspector: fixedProcessInspector{inspection: ProcessInspection{
			Allowed: true, Code: "host.process.allowed", Reason: "allowed",
			NativeTarget: "/private/worker", NativeWorkDir: "/private",
			Enforcement: hostprotocol.ProcessEnforcement{
				Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: "test", Mechanism: "unavailable",
			},
		}}, RequireProcessIsolation: true,
	}}).Handle(pluginRequest(t, request))
	if !response.OK || response.Result == nil || response.Result.Status != "denied" {
		t.Fatalf("strict Host policy did not deny an uncontained process: %+v", response)
	}
	var decision hostprotocol.EnforcementDecision
	if err := json.Unmarshal(response.Result.Payload, &decision); err != nil {
		t.Fatal(err)
	}
	if decision.Code != "host.process.isolation_unavailable" || decision.Permit != nil {
		t.Fatalf("unexpected strict isolation decision: %+v", decision)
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
