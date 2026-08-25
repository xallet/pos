package kernel

import (
	"testing"

	"github.com/akive/xallet/backend/protocol"
)

func TestBuildAuthorizationContextBindsDecisionToRequest(t *testing.T) {
	request := protocol.AuthorizationRequest{
		Protocol: protocol.AuthorizationProtocolVersion, RequestID: "request:1", Action: "apply",
		Capability: "worker.apply", PackageID: "package:worker/script", WorkerID: "worker:script/1",
		ApprovalID: "approval:1", CapabilityContext: []string{"process.direct"},
	}
	value, err := BuildAuthorizationContext(request, protocol.AuthorizationDecisionRecord{
		Protocol: protocol.AuthorizationProtocolVersion, RequestID: request.RequestID,
		Decision: protocol.AuthorizationApproved, Reason: "approved by Entity policy",
	})
	if err != nil {
		t.Fatal(err)
	}
	if value.Decision != protocol.AuthorizationApproved || value.ApprovalID != "approval:1" || value.WorkerID != "worker:script/1" || !value.AllowsAction() {
		t.Fatalf("unexpected authorization context: %+v", value)
	}
}

func TestBuildAuthorizationContextRejectsMismatchedApproval(t *testing.T) {
	request := protocol.AuthorizationRequest{
		Protocol: protocol.AuthorizationProtocolVersion, RequestID: "request:1", Action: "apply",
		Capability: "worker.apply", PackageID: "package:worker/script", ApprovalID: "approval:1",
	}
	_, err := BuildAuthorizationContext(request, protocol.AuthorizationDecisionRecord{
		Protocol: protocol.AuthorizationProtocolVersion, RequestID: request.RequestID,
		Decision: protocol.AuthorizationApproved, ApprovalID: "approval:2",
	})
	if err == nil {
		t.Fatal("expected mismatched approval to be rejected")
	}
}
