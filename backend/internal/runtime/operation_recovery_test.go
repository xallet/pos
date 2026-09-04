package runtime

import (
	"path/filepath"
	"testing"
)

func TestOpenControlPlaneBlocksInterruptedOperationsAfterRestart(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	control, err := OpenControlPlane(statePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := control.CreateOperation("computer.refresh", "computer:local")
	if err != nil {
		t.Fatal(err)
	}
	running, err := control.CreateOperation("permission.disable", "permission:grant:test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpdateOperation(running.ID, OperationRunning, "updating permission", nil); err != nil {
		t.Fatal(err)
	}
	waiting, err := control.CreateOperation("load.stop", "load:test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpdateOperation(waiting.ID, OperationRequiresApproval, "approval required", nil); err != nil {
		t.Fatal(err)
	}
	completed, err := control.CreateOperation("computer.refresh", "computer:done")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpdateOperation(completed.ID, OperationCompleted, "done", nil); err != nil {
		t.Fatal(err)
	}
	if err = control.Close(); err != nil {
		t.Fatal(err)
	}

	control, err = OpenControlPlane(statePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	for _, id := range []string{accepted.ID, running.ID} {
		value, getErr := control.GetOperation(id)
		if getErr != nil {
			t.Fatal(getErr)
		}
		if value.Status != OperationBlocked || value.CompletedAt == nil || value.Result["reason"] != "runtime_restarted" || value.Result["retryable"] != true {
			t.Fatalf("interrupted operation did not become retryable and blocked: %+v", value)
		}
	}
	stillWaiting, err := control.GetOperation(waiting.ID)
	if err != nil || stillWaiting.Status != OperationRequiresApproval || stillWaiting.CompletedAt == nil {
		t.Fatalf("approval operation should survive restart unchanged: value=%+v err=%v", stillWaiting, err)
	}
	stillCompleted, err := control.GetOperation(completed.ID)
	if err != nil || stillCompleted.Status != OperationCompleted || stillCompleted.Message != "done" {
		t.Fatalf("completed operation should survive restart unchanged: value=%+v err=%v", stillCompleted, err)
	}
}
