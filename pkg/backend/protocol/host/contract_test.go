package host

import (
	"path/filepath"
	"testing"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
)

func TestEnforcementRequestBindsAuthorizationToHostIdentity(t *testing.T) {
	request := validRequest()
	if err := request.Validate(); err != nil {
		t.Fatalf("valid request: %v", err)
	}
	request.WorkerID = "worker:other"
	if err := request.Validate(); err == nil {
		t.Fatal("expected mismatched Worker identity to fail")
	}
}

func TestCapabilityIntentsAreTypedAndDigestBound(t *testing.T) {
	path := filepath.Join(t.TempDir(), "packet")
	tests := []struct {
		name       string
		capability Capability
		bind       func(*EnforcementRequest)
	}{
		{name: "filesystem", capability: CapabilityFilesystemWrite, bind: func(value *EnforcementRequest) {
			value.Filesystem = &FilesystemIntent{Operation: "create", Path: path}
		}},
		{name: "network", capability: CapabilityNetworkConnect, bind: func(value *EnforcementRequest) {
			value.Network = &NetworkIntent{Operation: "connect", Protocol: "https", Host: "example.test", Port: 443}
		}},
		{name: "display", capability: CapabilityDisplayCapture, bind: func(value *EnforcementRequest) {
			value.Display = &DisplayIntent{Operation: "capture", SurfaceID: "surface:one"}
		}},
		{name: "peripheral", capability: CapabilityPeripheralAccess, bind: func(value *EnforcementRequest) {
			value.Peripheral = &PeripheralIntent{Operation: "access", Class: "camera"}
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			request := validRequest()
			request.Capability = testCase.capability
			request.Process = nil
			request.Authorization.CapabilityContext = []string{string(testCase.capability)}
			testCase.bind(&request)
			if err := request.Validate(); err != nil {
				t.Fatalf("validate typed Host intent: %v", err)
			}
			permit, err := NewCapabilityPermit(request, time.Now(), time.Minute)
			if err != nil || permit.IntentDigest == "" {
				t.Fatalf("create typed Host permit: permit=%+v err=%v", permit, err)
			}
		})
	}
}

func TestCapabilityRejectsUnrelatedOrMultipleIntents(t *testing.T) {
	request := validRequest()
	request.Capability = CapabilityNetworkConnect
	request.Authorization.CapabilityContext = []string{string(CapabilityNetworkConnect)}
	if err := request.Validate(); err == nil {
		t.Fatal("process intent must not satisfy network capability")
	}
	request.Network = &NetworkIntent{Operation: "connect", Protocol: "https", Host: "example.test", Port: 443}
	if err := request.Validate(); err == nil {
		t.Fatal("multiple native intents must be rejected")
	}
}

func TestNetworkIntentOnlyAllowsEphemeralGatewayListeners(t *testing.T) {
	for _, intent := range []NetworkIntent{
		{Operation: "listen", Protocol: "tcp", Host: "127.0.0.1", Port: 0},
		{Operation: "connect", Protocol: "tcp", Host: "127.0.0.1", Port: 0, Scope: NetworkScopeApplication},
		{Operation: "listen", Protocol: "tcp", Host: "127.0.0.1", Port: 0, Scope: "other"},
	} {
		if err := intent.Validate(); err == nil {
			t.Fatalf("invalid ephemeral network intent was accepted: %+v", intent)
		}
	}
	if err := (NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: 0, Scope: NetworkScopeApplication}).Validate(); err != nil {
		t.Fatalf("valid application listener intent: %v", err)
	}
	if err := (NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: 0, Scope: NetworkScopePeerRoute}).Validate(); err != nil {
		t.Fatalf("valid peer-route listener intent: %v", err)
	}
}

func TestEnforcementRequestRequiresCapabilityScope(t *testing.T) {
	request := validRequest()
	request.Authorization.CapabilityContext = nil
	if err := request.Validate(); err == nil {
		t.Fatal("expected missing Host capability scope to fail")
	}
}

func TestProcessPermitRejectsChangedNativeIntent(t *testing.T) {
	request := validRequest()
	permit, err := NewCapabilityPermit(request, time.Now(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	permit.NativeTarget = "/private/go"
	decision := EnforcementDecision{
		Protocol: Version, RequestID: request.RequestID, Capability: request.Capability,
		Allowed: true, Code: "host.process.allowed", Reason: "allowed", EnforcedAt: time.Now(), Permit: &permit,
	}
	changed := *request.Process
	changed.Args = append(changed.Args, "--changed")
	if err := ValidateProcessPermit(decision, request.Authorization, request.PackageID, request.NodeID, request.WorkerID, request.LoadID, changed, time.Now()); err == nil {
		t.Fatal("expected changed process intent to invalidate permit")
	}
}

func TestFilesystemPermitReturnsCanonicalNativeTarget(t *testing.T) {
	request := validRequest()
	request.Capability = CapabilityFilesystemWrite
	request.Process = nil
	request.Authorization.CapabilityContext = []string{string(CapabilityFilesystemWrite)}
	request.Filesystem = &FilesystemIntent{Operation: "create", Path: filepath.Join(t.TempDir(), "requested")}
	permit, err := NewCapabilityPermit(request, time.Now(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	permit.NativeTarget = filepath.Clean(request.Filesystem.Path)
	decision := EnforcementDecision{
		Protocol: Version, RequestID: request.RequestID, Capability: request.Capability,
		Allowed: true, Code: "host.filesystem.allowed", Reason: "allowed", EnforcedAt: time.Now(), Permit: &permit,
	}
	target, err := PermittedFilesystemTarget(decision, request, time.Now())
	if err != nil || target != permit.NativeTarget {
		t.Fatalf("canonical filesystem target: target=%q err=%v", target, err)
	}
	decision.Permit.NativeTarget = ""
	if _, err := PermittedFilesystemTarget(decision, request, time.Now()); err == nil {
		t.Fatal("filesystem permit without a canonical native target must fail")
	}
}

func validRequest() EnforcementRequest {
	return EnforcementRequest{
		Protocol: Version, RequestID: "load:one:host.process.spawn", Operation: OperationEnforce,
		Capability: CapabilityProcessSpawn, PackageID: "xallet.io/process-runner", NodeID: "node:main",
		WorkerID: "worker:one", PocketID: "pocket:one", ItemID: "worker", LoadID: "load:one",
		Process: &ProcessIntent{Command: "go", Args: []string{"version"}},
		Authorization: packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: "load:one:host.process.spawn", Decision: packageprotocol.AuthorizationApproved,
			Action: "apply", Capability: "worker.apply", PackageID: "xallet.io/process-runner", NodeID: "node:main",
			WorkerID: "worker:one", PocketID: "pocket:one", ItemID: "worker", ApprovalID: "approval:one",
			CapabilityContext: []string{string(CapabilityProcessSpawn)},
		},
	}
}
