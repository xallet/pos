package runtime

import (
	"path/filepath"
	"testing"
)

func TestPreparedCompositionTransitionIsSafeAcrossRestart(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	first, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	prior, err := first.SetDesiredRuntimeComposition(RuntimeComposition{ID: "prior"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	next := RuntimeComposition{ID: "next", Packages: []CompositionPackageReference{{ID: "xallet.manager.example"}}}
	if err := first.PrepareRuntimeCompositionTransition(next, prior.Revision); err != nil {
		t.Fatal(err)
	}
	if first.runtimeCompositionTransition == nil || first.runtimeCompositionTransition.Phase != runtimeCompositionTransitionPrepared {
		t.Fatalf("prepared transition was not retained: %+v", first.runtimeCompositionTransition)
	}
	if err := first.ControlPlane().Close(); err != nil {
		t.Fatal(err)
	}

	restored, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.ControlPlane().Close() })
	desired, found := restored.DesiredRuntimeComposition()
	if !found || desired.ID != prior.ID || desired.Revision != prior.Revision {
		t.Fatalf("interrupted preparation changed desired composition: found=%v value=%+v", found, desired)
	}
	if restored.runtimeCompositionTransition != nil {
		t.Fatalf("prepared transition marker survived recovery: %+v", restored.runtimeCompositionTransition)
	}
}

func TestDurableCompositionTransitionKeepsNewSelectionAcrossRestart(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	first, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	prior, err := first.SetDesiredRuntimeComposition(RuntimeComposition{ID: "prior"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	next := RuntimeComposition{ID: "next"}
	if err := first.PrepareRuntimeCompositionTransition(next, prior.Revision); err != nil {
		t.Fatal(err)
	}
	accepted, err := first.CommitRuntimeCompositionTransition(next, prior.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if accepted.ID != next.ID || accepted.Revision != prior.Revision+1 {
		t.Fatalf("unexpected accepted composition: %+v", accepted)
	}
	if err := first.ControlPlane().Close(); err != nil {
		t.Fatal(err)
	}

	restored, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.ControlPlane().Close() })
	desired, found := restored.DesiredRuntimeComposition()
	if !found || desired.ID != next.ID || desired.Revision != accepted.Revision {
		t.Fatalf("durable composition was not restored: found=%v value=%+v", found, desired)
	}
	if restored.runtimeCompositionTransition != nil {
		t.Fatalf("durable transition marker survived recovery: %+v", restored.runtimeCompositionTransition)
	}
}
