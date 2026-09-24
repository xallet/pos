package runtime

import (
	"context"
	"errors"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type failingCompositionSnapshot struct{ err error }

func (s failingCompositionSnapshot) load() (*persistedRuntimeState, error) { return nil, nil }
func (s failingCompositionSnapshot) save(*persistedRuntimeState) error     { return s.err }

func TestCompositionPersistenceFailureRestoresRuntimeSelection(t *testing.T) {
	catalog := NewCatalog(nil)
	store := NewStore(HostDesktop, catalog)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	old := &recordingLifecyclePackage{IDValue: "old"}
	supervisor.SetPlugin(old)
	manifest := PluginManifest{ID: "old", Version: "0.1.0", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{pluginprotocol.CapabilityHealth}}
	supervisor.activePluginManifests = map[string]PluginManifest{"old": manifest}
	prior, err := store.SetDesiredRuntimeComposition(RuntimeComposition{ID: "prior", Packages: []CompositionPackageReference{{ID: "old"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(HostDesktop, catalog, store, supervisor)
	server.SetRuntimeComposition(prior, []PluginManifest{manifest})
	diskErr := errors.New("injected persistence failure")
	store.snapshot = failingCompositionSnapshot{diskErr}
	mutation := RuntimeCompositionMutation{Composition: RuntimeComposition{ID: "empty"}, ExpectedRevision: uint64Pointer(prior.Revision)}
	if _, _, err := server.ApplyRuntimeComposition(context.Background(), mutation); !errors.Is(err, diskErr) {
		t.Fatalf("persistence error: %v", err)
	}
	if current, found := supervisor.plugins.Get("old"); !found || current != old || old.stopCall != 0 {
		t.Fatalf("Package changed before the durable transition boundary: %T, stops=%d", current, old.stopCall)
	}
	if desired, found := store.DesiredRuntimeComposition(); !found || desired.ID != prior.ID || desired.Revision != prior.Revision {
		t.Fatalf("failed write advanced desired state: %+v", desired)
	}
	if server.RuntimeComposition().ID != "prior" {
		t.Fatal("server advertised unpersisted composition")
	}
	active := supervisor.ActivePluginManifests()
	if len(active) != 1 || active[0].ID != "old" {
		t.Fatalf("active selection: %+v", active)
	}
	store.snapshot = nil
	accepted, _, err := server.ApplyRuntimeComposition(context.Background(), mutation)
	if err != nil || accepted.Revision != prior.Revision+1 {
		t.Fatalf("retry: %+v %v", accepted, err)
	}
	if _, found := supervisor.plugins.Get("old"); found {
		t.Fatal("successful retry retained removed Package")
	}
}
