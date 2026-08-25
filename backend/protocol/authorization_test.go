package protocol

import "testing"

func TestAuthorizationContextValidatesAndAllowsApprovedActions(t *testing.T) {
	value := AuthorizationContext{
		Protocol: AuthorizationProtocolVersion, Decision: AuthorizationApproved,
		Action: "apply", Capability: "worker.apply", PackageID: "package:worker/script",
		ApprovalID: "approval:1",
	}
	if err := value.Validate(); err != nil {
		t.Fatal(err)
	}
	if !value.AllowsAction() {
		t.Fatal("approved authorization should allow the action")
	}
}

func TestAuthorizationContextRejectsUnknownDecision(t *testing.T) {
	value := AuthorizationContext{Protocol: AuthorizationProtocolVersion, Decision: "maybe", Action: "apply", Capability: "worker.apply", PackageID: "package:worker/script"}
	if err := value.Validate(); err == nil {
		t.Fatal("expected unknown authorization decision to be rejected")
	}
}
