package kernel

import (
	"testing"

	"github.com/akive/xallet/backend/protocol"
)

func TestPlanWorkerHandoffAllowsAuthorizedStatelessRestart(t *testing.T) {
	request := workerHandoffRequest(protocol.WorkerHandoffRestart, false, protocol.AuthorizationApproved)
	plan, err := PlanWorkerHandoff(request, WorkerHandoffCandidate{
		NodeID: request.TargetNodeID, PackageID: request.PackageID, Trusted: true,
		Ready: true, PackageAvailable: true,
	}, WorkerHandoffPolicy{AllowRestart: true})
	if err != nil {
		t.Fatalf("plan Worker handoff: %v", err)
	}
	if plan.Decision != WorkerHandoffAllowed || plan.RequiresApproval || plan.Reason == "" {
		t.Fatalf("expected authorized handoff to be allowed: %+v", plan)
	}
}

func TestPlanWorkerHandoffBlocksPendingApprovalWithoutStartingTarget(t *testing.T) {
	request := workerHandoffRequest(protocol.WorkerHandoffRestart, false, protocol.AuthorizationPending)
	plan, err := PlanWorkerHandoff(request, WorkerHandoffCandidate{
		NodeID: request.TargetNodeID, PackageID: request.PackageID, Trusted: true,
		Ready: true, PackageAvailable: true,
	}, WorkerHandoffPolicy{AllowRestart: true})
	if err != nil {
		t.Fatalf("plan pending Worker handoff: %v", err)
	}
	if plan.Decision != WorkerHandoffBlocked || !plan.RequiresApproval {
		t.Fatalf("expected pending handoff to remain blocked: %+v", plan)
	}
}

func TestPlanWorkerHandoffRequiresCheckpointForStatefulWorker(t *testing.T) {
	request := workerHandoffRequest(protocol.WorkerHandoffRestart, true, protocol.AuthorizationApproved)
	plan, err := PlanWorkerHandoff(request, WorkerHandoffCandidate{
		NodeID: request.TargetNodeID, PackageID: request.PackageID, Trusted: true,
		Ready: true, PackageAvailable: true,
	}, WorkerHandoffPolicy{AllowRestart: true})
	if err != nil {
		t.Fatalf("plan stateful Worker handoff: %v", err)
	}
	if plan.Decision != WorkerHandoffBlocked || plan.Reason != "stateful Workers require checkpoint handoff" {
		t.Fatalf("expected stateful restart to be blocked: %+v", plan)
	}
}

func workerHandoffRequest(mode protocol.WorkerHandoffMode, stateful bool, decision protocol.AuthorizationDecision) protocol.WorkerHandoffRequest {
	return protocol.WorkerHandoffRequest{
		Protocol: protocol.WorkerHandoffProtocolVersion, RequestID: "handoff-test", IdempotencyKey: "handoff-idem",
		WorkerID: "worker:script", PackageID: "package:script", SourceNodeID: "node:source",
		TargetNodeID: "node:target", Mode: mode, DesiredStatus: "running", Stateful: stateful,
		Authorization: &protocol.AuthorizationContext{
			Protocol: protocol.AuthorizationProtocolVersion, Decision: decision,
			Action: "handoff", Capability: "worker.handoff", PackageID: "package:script",
			NodeID: "node:source", TargetNodeID: "node:target", WorkerID: "worker:script",
		},
	}
}
