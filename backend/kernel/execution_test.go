package kernel

import (
	"testing"

	"github.com/akive/xallet/backend/protocol"
)

func TestAdmitExecutionBindsResolvedPackageAndNode(t *testing.T) {
	admission, err := AdmitExecution(
		ExecutionAdmissionRequest{
			ID: "load-1:apply", Capability: "worker.apply", Action: "apply",
			PackageID: "package:worker", NodeID: "node:main", WorkerID: "worker-1",
		},
		[]ResolutionCandidate{{
			PackageID: "package:worker", NodeID: "node:main", Status: "available", Health: "healthy",
			Trust: "trusted", Capabilities: []string{"worker.apply"}, BuilderPackageID: "package:builder/python", WorkerID: "worker-1",
		}},
		protocol.AuthorizationDecisionRecord{Decision: protocol.AuthorizationApproved, Reason: "approved"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !admission.Allowed || admission.Resolution.Status != ResolutionResolved {
		t.Fatalf("unexpected admission: %+v", admission)
	}
	if admission.Authorization.PackageID != "package:worker" || admission.Authorization.NodeID != "node:main" || admission.Authorization.WorkerID != "worker-1" || admission.Authorization.BuilderPackageID != "package:builder/python" {
		t.Fatalf("authorization was not bound to the selected graph objects: %+v", admission.Authorization)
	}
}

func TestAdmitExecutionRejectsMismatchedBuilderSelection(t *testing.T) {
	_, err := AdmitExecution(
		ExecutionAdmissionRequest{
			ID: "load-1:apply", Capability: "worker.apply", Action: "apply",
			PackageID: "package:worker", NodeID: "node:main", BuilderPackageID: "package:builder/node",
		},
		[]ResolutionCandidate{{
			PackageID: "package:worker", NodeID: "node:main", Status: "available", Health: "healthy",
			Capabilities: []string{"worker.apply"}, BuilderPackageID: "package:builder/python",
		}},
		protocol.AuthorizationDecisionRecord{Decision: protocol.AuthorizationApproved},
	)
	if err == nil {
		t.Fatal("expected mismatched Builder selection to be rejected")
	}
}

func TestAdmitExecutionPreservesBlockedResolutionAndPendingAuthorization(t *testing.T) {
	blocked, err := AdmitExecution(
		ExecutionAdmissionRequest{ID: "load-1:apply", Capability: "worker.apply", Action: "apply"},
		[]ResolutionCandidate{{PackageID: "package:worker", NodeID: "node:main", Status: "unavailable", Capabilities: []string{"worker.apply"}}},
		protocol.AuthorizationDecisionRecord{Decision: protocol.AuthorizationApproved},
	)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Allowed || blocked.Resolution.Status == ResolutionResolved || blocked.Authorization.Protocol != "" {
		t.Fatalf("blocked resolution should not produce authorization: %+v", blocked)
	}

	pending, err := AdmitExecution(
		ExecutionAdmissionRequest{ID: "load-1:apply", Capability: "worker.apply", Action: "apply"},
		[]ResolutionCandidate{{PackageID: "package:worker", NodeID: "node:main", Status: "available", Health: "healthy", Capabilities: []string{"worker.apply"}}},
		protocol.AuthorizationDecisionRecord{Decision: protocol.AuthorizationPending, Reason: "approval required"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if pending.Allowed || pending.Authorization.Decision != protocol.AuthorizationPending {
		t.Fatalf("pending authorization should block invocation: %+v", pending)
	}
}
