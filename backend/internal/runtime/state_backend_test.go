package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseStateBackend(t *testing.T) {
	cases := []struct {
		in      string
		want    StateBackend
		wantErr bool
	}{
		{"", StateBackendFS, false},
		{"fs", StateBackendFS, false},
		{"sqlite", StateBackendSQLite, false},
		{"memory", StateBackendMemory, false},
		{" SQLITE ", StateBackendSQLite, false},
		{"MEmory", StateBackendMemory, false},
		{"postgres", "", true},
	}
	for _, tc := range cases {
		got, err := ParseStateBackend(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseStateBackend(%q) expected error, got %q", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseStateBackend(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("ParseStateBackend(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// roundTripPersist validates that Node and ControlEvent state written to a
// Store survives reopening via the given backend.
func roundTripPersist(t *testing.T, backend StateBackend) {
	t.Helper()
	dir := t.TempDir()
	// sqlite treats statePath only as the parent for control.db; use a real
	// path so the backend resolves the database location deterministically.
	statePath := filepath.Join(dir, "state.json")

	first, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), statePath, backend)
	if err != nil {
		t.Fatalf("open first store: %v", err)
	}
	if first.ControlPlane() == nil {
		t.Fatalf("backend %s: expected a control plane", backend)
	}
	if _, err := first.UpsertNode(NodeRecordInput{
		NodeID: "node-b", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, EntityID: "ent-1",
	}); err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	second, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), statePath, backend)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	if _, ok := second.GetNode("node-b"); !ok {
		t.Fatalf("backend %s: node-b not persisted after reopen", backend)
	}
}

func TestStateBackendPersistenceFS(t *testing.T) {
	t.Parallel()
	roundTripPersist(t, StateBackendFS)
}

func TestStateBackendPersistenceSQLite(t *testing.T) {
	t.Parallel()
	roundTripPersist(t, StateBackendSQLite)
}

// TestStateBackendSQLiteSingleFile asserts the sqlite backend collapses the
// runtime snapshot and control plane into one control.db and no state.json is
// produced.
func TestStateBackendSQLiteSingleFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	store, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), statePath, StateBackendSQLite)
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: "n1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, EntityID: "ent-1",
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	store.syncSeq = 42 // force a persisted runtime snapshot value
	store.mu.Lock()
	if err := store.persistLocked(); err != nil {
		store.mu.Unlock()
		t.Fatalf("persist: %v", err)
	}
	store.mu.Unlock()

	if _, err := os.Stat(statePath); err == nil {
		t.Fatalf("sqlite backend should not write %s (state.json)", statePath)
	}
	if _, err := os.Stat(filepath.Join(dir, "control.db")); err != nil {
		t.Fatalf("sqlite backend should write control.db: %v", err)
	}
}

// TestStateBackendMemoryIsEphemeral asserts the memory backend persists nothing
// and reopens with a clean, distinct store.
func TestStateBackendMemoryIsEphemeral(t *testing.T) {
	t.Parallel()
	store, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), "", StateBackendMemory)
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: "node-x", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, EntityID: "ent-1",
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if _, ok := store.GetNode("node-x"); !ok {
		t.Fatalf("memory backend should hold node in-process")
	}
	// A brand-new memory store must not share state.
	fresh, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), "", StateBackendMemory)
	if err != nil {
		t.Fatalf("open fresh memory store: %v", err)
	}
	if _, ok := fresh.GetNode("node-x"); ok {
		t.Fatalf("memory backend leaked state into a fresh store")
	}
}
