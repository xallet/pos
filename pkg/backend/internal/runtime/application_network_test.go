package runtime

import (
	"testing"
	"time"
)

func TestReconcilePocketNetworkRecordsKeepsIdentityAndPolicy(t *testing.T) {
	now := time.Date(2026, 8, 16, 0, 0, 0, 0, time.UTC)
	spec := PocketSpec{
		Name: "support",
		Networks: map[string]NetworkSpec{
			"services": {Scope: "xallet", Internal: false},
		},
		Items: map[string]PocketItem{
			"api":    {Networks: []string{"services"}},
			"worker": {Networks: []string{"services"}},
		},
	}
	plan := PocketPlan{Items: []PlannedItem{
		{ItemID: "api", EngineID: EngineDocker},
		{ItemID: "worker", EngineID: EnginePodman},
	}}

	first := reconcilePocketNetworkRecords("support", nil, spec, plan, now)
	if len(first) != 1 {
		t.Fatalf("expected one network record, got %d", len(first))
	}
	if first[0].Driver != "xallet" || first[0].Scope != "xallet" || first[0].Status != PocketNetworkPlanned {
		t.Fatalf("unexpected network record defaults: %+v", first[0])
	}

	first[0].Status = PocketNetworkAttached
	first[0].Attachments = []PocketNetworkAttachment{{PocketID: "pocket-1", InstanceID: "load-1", ServiceID: "api", EngineID: EngineDocker}}
	second := reconcilePocketNetworkRecords("support", first, spec, plan, now.Add(time.Minute))
	if second[0].ID != first[0].ID || len(second[0].Attachments) != 1 {
		t.Fatalf("network identity or attachments were not preserved: %+v", second[0])
	}
}
