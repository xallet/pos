package protocol

import "testing"

func TestWorkerHandoffRequestValidatesPortableIntent(t *testing.T) {
	request := WorkerHandoffRequest{
		Protocol: WorkerHandoffProtocolVersion, RequestID: "handoff-1", IdempotencyKey: "idem-1",
		WorkerID: "worker:script", PackageID: "package:script", SourceNodeID: "node:source",
		TargetNodeID: "node:target", Mode: WorkerHandoffRestart, DesiredStatus: "running",
	}
	if err := request.Validate(); err != nil {
		t.Fatalf("validate Worker handoff: %v", err)
	}
	request.TargetNodeID = request.SourceNodeID
	if err := request.Validate(); err == nil {
		t.Fatal("expected same-Node Worker handoff to be rejected")
	}
}

func TestWorkerHandoffAuthorizationMustMatchExactNodes(t *testing.T) {
	request := WorkerHandoffRequest{
		Protocol: WorkerHandoffProtocolVersion, RequestID: "handoff-2", IdempotencyKey: "idem-2",
		WorkerID: "worker:script", PackageID: "package:script", SourceNodeID: "node:source",
		TargetNodeID: "node:target", Mode: WorkerHandoffRestart, DesiredStatus: "running",
		Authorization: &AuthorizationContext{
			Protocol: AuthorizationProtocolVersion, Decision: AuthorizationApproved,
			Action: "handoff", Capability: "worker.handoff", PackageID: "package:script",
			NodeID: "node:source", TargetNodeID: "node:target", WorkerID: "worker:script",
		},
	}
	if err := request.Validate(); err != nil {
		t.Fatalf("validate authorized handoff: %v", err)
	}
	if err := request.ValidateAuthorization(); err != nil {
		t.Fatalf("validate handoff authorization: %v", err)
	}
	request.Authorization.TargetNodeID = "node:other"
	if err := request.ValidateAuthorization(); err == nil {
		t.Fatal("expected target Node mismatch to be rejected")
	}
}

func TestWorkerHandoffTransitionIsMonotonic(t *testing.T) {
	valid := [][2]WorkerHandoffStage{
		{WorkerHandoffRequested, WorkerHandoffPrepared},
		{WorkerHandoffPrepared, WorkerHandoffSourceStopped},
		{WorkerHandoffSourceStopped, WorkerHandoffTargetStarted},
		{WorkerHandoffTargetStarted, WorkerHandoffCommitted},
	}
	for _, transition := range valid {
		if err := ValidateWorkerHandoffTransition(transition[0], transition[1]); err != nil {
			t.Errorf("valid transition %q -> %q: %v", transition[0], transition[1], err)
		}
	}
	if err := ValidateWorkerHandoffTransition(WorkerHandoffCommitted, WorkerHandoffPrepared); err == nil {
		t.Fatal("expected committed handoff to be terminal")
	}
}
