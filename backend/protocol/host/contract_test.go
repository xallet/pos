package host

import (
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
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
