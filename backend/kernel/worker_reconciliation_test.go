package kernel

import (
	"testing"
	"time"
)

func TestReconcileWorkerUsesOneDecisionForDesiredLifecycle(t *testing.T) {
	now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		input   WorkerReconciliationInput
		action  WorkerReconcileAction
		status  string
		message string
	}{
		{name: "starts missing worker", input: WorkerReconciliationInput{DesiredStatus: "running", Now: now}, action: WorkerReconcileStart, status: "starting"},
		{name: "waits for an in-progress start", input: WorkerReconciliationInput{DesiredStatus: "running", Starting: true, Now: now}, action: WorkerReconcileWait, status: "starting"},
		{name: "normal exit does not restart on failure", input: WorkerReconciliationInput{DesiredStatus: "running", Termination: WorkerTerminationNormal, Restart: RestartPolicy{Mode: "on-failure"}, Now: now}, action: WorkerReconcileNoop, status: "stopped"},
		{name: "normal exit restarts always policy", input: WorkerReconciliationInput{DesiredStatus: "running", Termination: WorkerTerminationNormal, Restart: RestartPolicy{Mode: "always"}, Now: now}, action: WorkerReconcileStart, status: "starting"},
		{name: "stops unwanted worker", input: WorkerReconciliationInput{DesiredStatus: "stopped", Running: true, Now: now}, action: WorkerReconcileStop, status: "stopping"},
		{name: "stops an in-progress worker", input: WorkerReconciliationInput{DesiredStatus: "stopped", Starting: true, Now: now}, action: WorkerReconcileStop, status: "stopping"},
		{name: "waits for backoff", input: WorkerReconciliationInput{DesiredStatus: "running", RestartAttempts: 1, NextRestartAt: timePtr(now.Add(time.Minute)), Now: now}, action: WorkerReconcileWait, status: "starting"},
		{name: "restarts after failure", input: WorkerReconciliationInput{DesiredStatus: "running", RestartAttempts: 1, NextRestartAt: timePtr(now.Add(-time.Second)), Now: now}, action: WorkerReconcileRestart, status: "starting"},
		{name: "probes before threshold", input: WorkerReconciliationInput{DesiredStatus: "running", Running: true, HealthConfigured: true, ConsecutiveHealthFailures: 1, Restart: RestartPolicy{UnhealthyThreshold: 2}, Now: now}, action: WorkerReconcileProbe, status: "starting"},
		{name: "fails when retries exhausted", input: WorkerReconciliationInput{DesiredStatus: "running", RestartAttempts: 2, Restart: RestartPolicy{MaxAttempts: 2}, Now: now}, action: WorkerReconcileFail, status: "failed", message: "automatic restart limit reached"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			decision, err := ReconcileWorker(testCase.input)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Action != testCase.action || decision.Status != testCase.status {
				t.Fatalf("decision=%+v, want action=%s status=%s", decision, testCase.action, testCase.status)
			}
			if testCase.message != "" && decision.Message != testCase.message {
				t.Fatalf("message=%q, want %q", decision.Message, testCase.message)
			}
		})
	}
}

func TestReconcileWorkerRejectsAmbiguousDesiredState(t *testing.T) {
	if _, err := ReconcileWorker(WorkerReconciliationInput{DesiredStatus: "created"}); err == nil {
		t.Fatal("expected unsupported desired status to fail")
	}
	if _, err := ReconcileWorker(WorkerReconciliationInput{DesiredStatus: "running", RestartAttempts: -1}); err == nil {
		t.Fatal("expected negative retry counter to fail")
	}
}

func timePtr(value time.Time) *time.Time { return &value }
