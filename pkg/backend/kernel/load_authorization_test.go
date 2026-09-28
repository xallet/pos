package kernel

import (
	"strings"
	"testing"
	"time"
)

func TestBuildLoadGrantOwnsNormalizationAndTerminalLifecycle(t *testing.T) {
	now := time.Date(2026, time.September, 25, 12, 0, 0, 0, time.UTC)
	value, err := BuildLoadGrant(LoadGrantInput{
		Name: " Remote work ", LoadID: " load:one ", Actions: []string{"STOP", "start", "start"},
	}, "entity:one", "grant:one", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if value.Name != "Remote work" || value.LoadID != "load:one" || value.Approval != ApprovalEveryTime ||
		!value.Enabled || strings.Join(value.Actions, ",") != "start,stop" {
		t.Fatalf("grant was not normalized: %+v", value)
	}
	revoked, status, err := ChangeLoadGrantStatus(value, "entity:one", false, true, now.Add(time.Minute))
	if err != nil || status != "revoked" || revoked.Enabled || revoked.RevokedAt == nil {
		t.Fatalf("grant was not revoked terminally: value=%+v status=%s err=%v", revoked, status, err)
	}
	if _, _, err := ChangeLoadGrantStatus(revoked, "entity:one", true, false, now.Add(2*time.Minute)); err == nil {
		t.Fatal("revoked grant was re-enabled")
	}
	if merged, persist := MergeLoadGrant(&revoked, value); persist || merged.RevokedAt == nil {
		t.Fatalf("stale grant replaced terminal revocation: %+v persist=%v", merged, persist)
	}
}

func TestPlanLoadActionAuthorizationOwnsGrantMatchingAndApprovalCreation(t *testing.T) {
	now := time.Date(2026, time.September, 25, 12, 0, 0, 0, time.UTC)
	request := LoadActionAuthorizationRequest{
		EntityID: "entity:one", LocalNodeID: "node:main", LoadID: "load:one", PlacementLoadID: "load:one",
		PocketID: "pocket:one", ServiceID: "service:one", TargetNodeID: "node:guest",
		PlacementRevision: 2, Action: "start", GrantID: "grant:one",
	}
	grant := LoadGrant{
		ID: "grant:one", EntityID: "entity:one", ServiceID: "service:one", PocketID: "pocket:one",
		TargetNodeID: "node:guest", Actions: []string{"start"}, Approval: ApprovalEveryTime, Enabled: true,
	}
	plan, err := PlanLoadActionAuthorization(request, &grant, nil, "approval:one", now)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Allowed || !plan.PersistApproval || plan.Approval.Status != LoadApprovalPending ||
		plan.Approval.RequestedByNodeID != "node:main" || plan.Approval.PlacementRevision != 2 {
		t.Fatalf("unexpected pending approval plan: %+v", plan)
	}
	grant.Approval = ApprovalAutomatic
	automatic, err := PlanLoadActionAuthorization(request, &grant, nil, "approval:auto", now)
	if err != nil || !automatic.Allowed || automatic.Approval.Status != LoadApprovalApproved || automatic.Approval.ApprovedByNodeID != "node:main" {
		t.Fatalf("automatic grant was not approved: plan=%+v err=%v", automatic, err)
	}
}

func TestPlanLoadActionAuthorizationBindsExistingApprovalAndLocalAction(t *testing.T) {
	now := time.Date(2026, time.September, 25, 12, 0, 0, 0, time.UTC)
	local, err := PlanLoadActionAuthorization(LoadActionAuthorizationRequest{
		EntityID: "entity:one", LocalNodeID: "node:main", LoadID: "load:one", ServiceID: "service:one",
		TargetNodeID: "node:main", Action: "start",
	}, nil, nil, "", now)
	if err != nil || !local.Allowed || local.PersistApproval {
		t.Fatalf("local action unexpectedly required approval: plan=%+v err=%v", local, err)
	}
	request := LoadActionAuthorizationRequest{
		EntityID: "entity:one", LocalNodeID: "node:main", LoadID: "load:one", ServiceID: "service:one",
		TargetNodeID: "node:guest", PlacementRevision: 1, Action: "logs", ApprovalID: "approval:one",
	}
	approval := LoadApproval{
		ID: "approval:one", EntityID: "entity:one", LoadID: "load:one", ServiceID: "service:one",
		TargetNodeID: "node:guest", PlacementRevision: 1, Action: "logs", Status: LoadApprovalApproved,
	}
	plan, err := PlanLoadActionAuthorization(request, nil, &approval, "", now)
	if err != nil || !plan.Allowed || plan.PersistApproval {
		t.Fatalf("existing approval was not honored: plan=%+v err=%v", plan, err)
	}
	approval.TargetNodeID = "node:other"
	if _, err := PlanLoadActionAuthorization(request, nil, &approval, "", now); err == nil {
		t.Fatal("mismatched approval was accepted")
	}
	approval.TargetNodeID = "node:guest"
	approval.ID = "approval:other"
	if _, err := PlanLoadActionAuthorization(request, nil, &approval, "", now); err == nil {
		t.Fatal("approval with a different identity was accepted")
	}
}

func TestDecideLoadApprovalRequiresCoordinator(t *testing.T) {
	now := time.Date(2026, time.September, 25, 12, 0, 0, 0, time.UTC)
	value := LoadApproval{ID: "approval:one", EntityID: "entity:one", Status: LoadApprovalPending}
	if _, err := DecideLoadApproval(value, "entity:one", "node:coordinator", "node:guest", true, now); err == nil {
		t.Fatal("non-coordinator decided approval")
	}
	approved, err := DecideLoadApproval(value, "entity:one", "node:coordinator", "node:coordinator", true, now)
	if err != nil || approved.Status != LoadApprovalApproved || approved.ApprovedByNodeID != "node:coordinator" {
		t.Fatalf("coordinator decision failed: value=%+v err=%v", approved, err)
	}
}
