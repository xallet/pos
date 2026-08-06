package runtime

import (
	"testing"
	"time"
)

func TestServiceStartupDeadlinePrefersPolicy(t *testing.T) {
	service := ApplicationService{
		Health:  &ContainerHealthSpec{StartPeriodSeconds: 12, IntervalSeconds: 3, Retries: 5},
		Startup: &StartupPolicy{DeadlineSeconds: 7},
	}
	if got := serviceStartupDeadline(service, ""); got != 7*time.Second {
		t.Fatalf("expected policy deadline to win, got %v", got)
	}
}

func TestServiceStartupDeadlineFallsBackToDerivedHealth(t *testing.T) {
	service := ApplicationService{
		Health: &ContainerHealthSpec{StartPeriodSeconds: 20, IntervalSeconds: 2, Retries: 6},
	}
	got := serviceStartupDeadline(service, "")
	want := 20*time.Second + 2*time.Second*6
	if got != want {
		t.Fatalf("expected health-derived deadline %v, got %v", want, got)
	}
}

func TestServiceStartupDeadlineDefault(t *testing.T) {
	if got := serviceStartupDeadline(ApplicationService{}, ""); got != 30*time.Second {
		t.Fatalf("expected default deadline, got %v", got)
	}
}

func TestDependencyConditionParsing(t *testing.T) {
	cases := []struct {
		condition string
		want      dependencyConditionKind
	}{
		{"", dependencyConditionNone},
		{"service_started", dependencyConditionStarted},
		{"service_healthy", dependencyConditionHealthy},
		{"bogus", dependencyConditionNone},
	}
	for _, c := range cases {
		if got := dependencyCondition(c.condition); got != c.want {
			t.Fatalf("condition %q: got %v, want %v", c.condition, got, c.want)
		}
	}
}

func TestReadinessForCondition(t *testing.T) {
	healthy := EngineInstanceState{Running: true, Healthy: true}
	started := EngineInstanceState{Running: true, Healthy: false}

	if !readinessForCondition(dependencyConditionHealthy)(healthy) {
		t.Fatal("healthy condition should accept running+healthy")
	}
	if readinessForCondition(dependencyConditionHealthy)(started) {
		t.Fatal("healthy condition should reject running-only")
	}
	if !readinessForCondition(dependencyConditionStarted)(started) {
		t.Fatal("started condition should accept running-only")
	}
	if readinessForCondition(dependencyConditionStarted)(EngineInstanceState{Running: false}) {
		t.Fatal("started condition should reject not-running")
	}
}
