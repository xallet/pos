package runtime

import (
	"path/filepath"
	"testing"
)

func TestKernelLoadStateStoreOwnsFinalLifecycleState(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	loadID := "11111111-1111-4111-8111-111111111111"
	catalog := NewCatalog([]Manifest{{ID: loadID, ServiceID: "worker"}})
	store, err := NewStoreWithBackend(HostDesktop, catalog, statePath, StateBackendSQLite)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	store.SetDesiredStatus(loadID, StatusRunning)
	store.SetBuilderPackageID(loadID, "package:builder/python")
	store.SetStatus(loadID, StatusStarting, "starting Worker")
	record, err := store.ControlPlane().loadStateRepository().GetLoadState(loadID)
	if err != nil {
		t.Fatalf("read kernel Load state: %v", err)
	}
	if record.DesiredStatus != string(StatusRunning) || record.Status != string(StatusStarting) || record.BuilderPackageID != "package:builder/python" {
		t.Fatalf("kernel Load state did not receive final lifecycle fields: %+v", record)
	}

	// Change only the kernel-owned record after the runtime snapshot has been
	// written. Reopening must restore these portable fields from the kernel
	// boundary while retaining the runtime snapshot as the private detail store.
	if _, err := store.ControlPlane().db.Exec(`UPDATE load_states SET desired_status=?,status=? WHERE load_id=?`, string(StatusStopped), string(StatusBlocked), loadID); err != nil {
		t.Fatalf("update kernel Load state: %v", err)
	}
	if err := store.ControlPlane().Close(); err != nil {
		t.Fatalf("close first control plane: %v", err)
	}

	reopened, err := NewStoreWithBackend(HostDesktop, catalog, statePath, StateBackendSQLite)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	state, ok := reopened.Get(loadID)
	if !ok {
		t.Fatalf("reopened Store lost Load state")
	}
	if state.DesiredStatus != StatusStopped || state.Status != StatusBlocked {
		t.Fatalf("reopened Store did not use kernel final state: %+v", state)
	}
}
