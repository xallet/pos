package runtime

import (
	"testing"
	"time"
)

func TestBuildServiceHealthViewsAggregatesReplicas(t *testing.T) {
	record := ApplicationRecord{
		ID:     "webstack",
		Status: ApplicationRunning,
		Plan: ApplicationPlan{Services: []PlannedService{
			{ServiceID: "api", Replicas: 2},
			{ServiceID: "web", Replicas: 1},
		}},
		Instances: []ApplicationInstance{
			{ID: "i1", ServiceID: "api", Replica: 1, Status: InstanceRunning, Healthy: true, Health: "healthy"},
			{ID: "i2", ServiceID: "api", Replica: 2, Status: InstanceRunning, Healthy: false, Health: "unhealthy", LastError: "container health is unhealthy"},
			{ID: "i3", ServiceID: "web", Replica: 1, Status: InstanceRunning, Healthy: true, Health: "healthy"},
		},
	}

	views := buildServiceHealthViews(record)
	if len(views) != 2 {
		t.Fatalf("expected 2 service views, got %d", len(views))
	}

	api := views[0]
	if api.ServiceID != "api" {
		t.Fatalf("first view should be api, got %s", api.ServiceID)
	}
	if api.Desired != 2 || api.Running != 2 || api.Ready != 1 || api.Failed != 1 {
		t.Fatalf("api aggregation unexpected: %+v", api)
	}
	if api.Status != ServiceHealthDegraded {
		t.Fatalf("api should be degraded, got %s", api.Status)
	}
	if len(api.Replicas) != 2 {
		t.Fatalf("api should have 2 replicas, got %d", len(api.Replicas))
	}

	web := views[1]
	if web.ServiceID != "web" {
		t.Fatalf("second view should be web, got %s", web.ServiceID)
	}
	if web.Desired != 1 || web.Running != 1 || web.Ready != 1 || web.Failed != 0 {
		t.Fatalf("web aggregation unexpected: %+v", web)
	}
	if web.Status != ServiceHealthHealthy {
		t.Fatalf("web should be healthy, got %s", web.Status)
	}
}

func TestBuildServiceHealthMarksFailedWhenNoReadyReplicas(t *testing.T) {
	record := ApplicationRecord{
		ID:     "broken",
		Status: ApplicationFailed,
		Plan: ApplicationPlan{Services: []PlannedService{
			{ServiceID: "api", Replicas: 1},
		}},
		Instances: []ApplicationInstance{
			{ServiceID: "api", Replica: 1, Status: InstanceFailed, Healthy: false, LastError: "pull failed"},
		},
	}

	views := buildServiceHealthViews(record)
	if len(views) != 1 {
		t.Fatalf("expected 1 view, got %d", len(views))
	}
	view := views[0]
	if view.Status != ServiceHealthFailed {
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
	record := ApplicationRecord{
		ID:     "booting",
		Status: ApplicationStarting,
		Plan: ApplicationPlan{Services: []PlannedService{
			{ServiceID: "api", Replicas: 1},
		}},
		Instances: []ApplicationInstance{
			{ServiceID: "api", Replica: 1, Status: InstanceRunning, Healthy: true},
		},
	}

	views := buildServiceHealthViews(record)
	if views[0].Status != ServiceHealthStarting {
		t.Fatalf("expected starting during app startup, got %s", views[0].Status)
	}
}

func TestBuildPlannedViewsForUnstartedApplication(t *testing.T) {
	record := ApplicationRecord{
		ID:        "pending",
		Status:    ApplicationPlanned,
		Instances: nil,
		Spec: ApplicationSpec{Services: map[string]ApplicationService{
			"api": {Replicas: 2},
			"web": {Replicas: 1},
		}},
	}

	views := buildServiceHealthViews(record)
	if len(views) != 0 {
		t.Fatalf("expected no instance-based views, got %d", len(views))
	}
	planned := buildPlannedServiceViews(record)
	if len(planned) != 2 {
		t.Fatalf("expected 2 planned views, got %d", len(planned))
	}
	if planned[0].ServiceID != "api" || planned[0].Desired != 2 {
		t.Fatalf("planned api view unexpected: %+v", planned[0])
	}
	if planned[0].Status != ServiceHealthUnknown {
		t.Fatalf("planned service should be unknown, got %s", planned[0].Status)
	}
}

func TestServiceHealthViewObservedAtUsesLatestInstance(t *testing.T) {
	earlier := time.Now().UTC().Add(-time.Minute)
	later := time.Now().UTC()
	record := ApplicationRecord{
		ID:     "replicas",
		Status: ApplicationRunning,
		Plan: ApplicationPlan{Services: []PlannedService{
			{ServiceID: "api", Replicas: 2},
		}},
		Instances: []ApplicationInstance{
			{ServiceID: "api", Replica: 1, Status: InstanceRunning, Healthy: true, ObservedAt: earlier},
			{ServiceID: "api", Replica: 2, Status: InstanceRunning, Healthy: true, ObservedAt: later},
		},
	}

	views := buildServiceHealthViews(record)
	if !views[0].ObservedAt.Equal(later) {
		t.Fatalf("expected latest observedAt, got %v", views[0].ObservedAt)
	}
}
