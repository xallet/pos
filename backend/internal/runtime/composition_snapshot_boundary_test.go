package runtime

import (
	"path/filepath"
	"testing"
)

func TestCompositionSnapshotDoesNotDependOnGraphSynchronization(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), path, StateBackendFS)
	if err != nil {
		t.Fatal(err)
	}
	// Composition changes no graph objects. A graph database failure must not
	// report a failed revision after its filesystem snapshot has committed.
	if err := store.ControlPlane().Close(); err != nil {
		t.Fatal(err)
	}
	accepted, err := store.SetDesiredRuntimeComposition(RuntimeComposition{ID: "snapshot-only"}, nil)
	if err != nil {
		t.Fatalf("composition depends on unrelated graph synchronization: %v", err)
	}
	persisted, err := store.snapshot.load()
	if err != nil || persisted.RuntimeComposition == nil {
		t.Fatalf("missing composition snapshot: %v", err)
	}
	current, found := store.DesiredRuntimeComposition()
	if !found || current.Revision != accepted.Revision || persisted.RuntimeComposition.Revision != accepted.Revision || persisted.RuntimeComposition.ID != current.ID {
		t.Fatal("accepted, in-memory, and persisted revisions disagree")
	}
}
