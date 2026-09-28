package runtime

import (
	"testing"
	"time"
)

func TestBuildItemHealthViewsAggregatesLoads(t *testing.T) {
	record := PocketRuntimeRecord{
		ID:     "webstack",
		Status: PocketRunning,
		Plan: PocketPlan{Items: []PlannedItem{
			{ItemID: "api", Replicas: 2},
			{ItemID: "web", Replicas: 1},
		}},
		Loads: []Load{
			{ID: "i1", ServiceID: "api", Replica: 1, Status: LoadRunning, Healthy: true, Health: "healthy"},
			{ID: "i2", ServiceID: "api", Replica: 2, Status: LoadRunning, Healthy: false, Health: "unhealthy", LastError: "container health is unhealthy"},
			{ID: "i3", ServiceID: "web", Replica: 1, Status: LoadRunning, Healthy: true, Health: "healthy"},
		},
	}

	views := buildItemHealthViews(record)
	if len(views) != 2 {
		t.Fatalf("expected 2 service views, got %d", len(views))
	}

	api := views[0]
	if api.ItemID != "api" {
		t.Fatalf("first view should be api, got %s", api.ItemID)
	}
	if api.Desired != 2 || api.Running != 2 || api.Ready != 1 || api.Failed != 1 {
		t.Fatalf("api aggregation unexpected: %+v", api)
	}
	if api.Status != PocketItemHealthDegraded {
		t.Fatalf("api should be degraded, got %s", api.Status)
	}
	if len(api.Loads) != 2 {
		t.Fatalf("api should have 2 loads, got %d", len(api.Loads))
	}

	web := views[1]
	if web.ItemID != "web" {
		t.Fatalf("second view should be web, got %s", web.ItemID)
	}
	if web.Desired != 1 || web.Running != 1 || web.Ready != 1 || web.Failed != 0 {
		t.Fatalf("web aggregation unexpected: %+v", web)
	}
	if web.Status != PocketItemHealthHealthy {
		t.Fatalf("web should be healthy, got %s", web.Status)
	}
}

func TestBuildItemHealthMarksFailedWhenNoReadyLoads(t *testing.T) {
	record := PocketRuntimeRecord{
		ID:     "broken",
		Status: PocketFailed,
		Plan: PocketPlan{Items: []PlannedItem{
			{ItemID: "api", Replicas: 1},
		}},
		Loads: []Load{
			{ServiceID: "api", Replica: 1, Status: LoadFailed, Healthy: false, LastError: "pull failed"},
		},
	}

	views := buildItemHealthViews(record)
	if len(views) != 1 {
		t.Fatalf("expected 1 view, got %d", len(views))
	}
	view := views[0]
	if view.Status != PocketItemHealthFailed {
		t.Fatalf("expected failed, got %s", view.Status)
	}
	if view.Failed != 1 || view.Ready != 0 {
		t.Fatalf("aggregation unexpected: %+v", view)
	}
	if view.Message != "pull failed" {
		t.Fatalf("expected failure message, got %q", view.Message)
	}
}

func TestBuildHealthStartupState(t *testing.T) {
	record := PocketRuntimeRecord{
		ID:     "booting",
		Status: PocketStarting,
		Plan: PocketPlan{Items: []PlannedItem{
			{ItemID: "api", Replicas: 1},
		}},
		Loads: []Load{
			{ServiceID: "api", Replica: 1, Status: LoadRunning, Healthy: true},
		},
	}

	views := buildItemHealthViews(record)
	if views[0].Status != PocketItemHealthStarting {
		t.Fatalf("expected starting during app startup, got %s", views[0].Status)
	}
}

func TestBuildPlannedItemViewsForUnstartedPocket(t *testing.T) {
	record := PocketRuntimeRecord{
		ID:     "pending",
		Status: PocketPlanned,
		Loads:  nil,
		Spec: PocketSpec{Items: map[string]PocketItem{
			"api": {Replicas: 2},
			"web": {Replicas: 1},
		}},
	}

	views := buildItemHealthViews(record)
	if len(views) != 0 {
		t.Fatalf("expected no instance-based views, got %d", len(views))
	}
	planned := buildPlannedItemViews(record)
	if len(planned) != 2 {
		t.Fatalf("expected 2 planned views, got %d", len(planned))
	}
	if planned[0].ItemID != "api" || planned[0].Desired != 2 {
		t.Fatalf("planned api view unexpected: %+v", planned[0])
	}
	if planned[0].Status != PocketItemHealthUnknown {
		t.Fatalf("planned Item should be unknown, got %s", planned[0].Status)
	}
}

func TestItemHealthViewObservedAtUsesLatestLoad(t *testing.T) {
	earlier := time.Now().UTC().Add(-time.Minute)
	later := time.Now().UTC()
	record := PocketRuntimeRecord{
		ID:     "replicas",
		Status: PocketRunning,
		Plan: PocketPlan{Items: []PlannedItem{
			{ItemID: "api", Replicas: 2},
		}},
		Loads: []Load{
			{ServiceID: "api", Replica: 1, Status: LoadRunning, Healthy: true, ObservedAt: earlier},
			{ServiceID: "api", Replica: 2, Status: LoadRunning, Healthy: true, ObservedAt: later},
		},
	}

	views := buildItemHealthViews(record)
	if !views[0].ObservedAt.Equal(later) {
		t.Fatalf("expected latest observedAt, got %v", views[0].ObservedAt)
	}
}

func TestItemHealthViewExposesDependencyTopology(t *testing.T) {
	record := PocketRuntimeRecord{
		ID:     "stack",
		Status: PocketRunning,
		Spec: PocketSpec{Items: map[string]PocketItem{
			"api": {DependsOn: map[string]Dependency{"db": {Condition: "service_healthy"}}},
			"db":  {Health: &ContainerHealthSpec{}},
		}},
		Plan: PocketPlan{Items: []PlannedItem{
			{ItemID: "db", Replicas: 1},
			{ItemID: "api", Replicas: 1},
		}},
		Loads: []Load{
			{ServiceID: "db", Replica: 1, Status: LoadRunning, Healthy: true},
			{ServiceID: "api", Replica: 1, Status: LoadRunning, Healthy: true},
		},
	}

	views := buildItemHealthViews(record)
	byID := make(map[string]PocketItemHealthView, len(views))
	for _, view := range views {
		byID[view.ItemID] = view
	}
	db := byID["db"]
	api := byID["api"]
	if db.Order != 0 || api.Order != 1 {
		t.Fatalf("expected db order 0 and api order 1, got db=%d api=%d", db.Order, api.Order)
	}
	if len(api.DependsOn) != 1 || api.DependsOn[0].ItemID != "db" || api.DependsOn[0].Condition != "service_healthy" {
		t.Fatalf("expected api to depend on db (healthy), got %+v", api.DependsOn)
	}
	if len(db.DependsOn) != 0 {
		t.Fatalf("expected db to have no dependencies, got %+v", db.DependsOn)
	}
}

func TestBuildPocketHealthViewAggregatesItemReadiness(t *testing.T) {
	now := time.Now().UTC()
	items := []PocketItemHealthView{
		{ItemID: "database", Status: PocketItemHealthHealthy, ObservedAt: now.Add(-time.Second)},
		{ItemID: "api", Status: PocketItemHealthDegraded, Message: "one replica is unhealthy", ObservedAt: now},
		{ItemID: "worker", Status: PocketItemHealthFailed, Message: "image pull failed", ObservedAt: now.Add(-2 * time.Second)},
	}
	view := buildPocketHealthView(PocketView{
		PocketID: "workspace", Status: string(PocketRunning),
	}, items)
	if view.Status != PocketItemHealthDegraded {
		t.Fatalf("expected degraded aggregate, got %s", view.Status)
	}
	if view.DesiredItems != 3 || view.ReadyItems != 1 || view.DegradedItems != 1 || view.FailedItems != 1 {
		t.Fatalf("unexpected aggregate counts: %+v", view)
	}
	if view.Message != "one replica is unhealthy" {
		t.Fatalf("expected first actionable message, got %q", view.Message)
	}
	if !view.ObservedAt.Equal(now) {
		t.Fatalf("expected latest item observation, got %v", view.ObservedAt)
	}
}

func TestBuildPocketHealthViewMarksPlannedPocketUnknown(t *testing.T) {
	view := buildPocketHealthView(PocketView{PocketID: "pending", Status: string(PocketPlanned)}, []PocketItemHealthView{
		{ItemID: "worker", Status: PocketItemHealthUnknown},
	})
	if view.Status != PocketItemHealthUnknown {
		t.Fatalf("expected unknown planned health, got %s", view.Status)
	}
}
