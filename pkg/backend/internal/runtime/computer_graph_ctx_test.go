package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestComputerInventoryUsesCTXGraphAndRepairsItOnRestart(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	control := store.ControlPlane()
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	inventory := HostRuntimeInventory{
		NodeID: identity.NodeID, ObservedAt: now,
		Packages: []HostRuntimePackage{{
			Schema: "xallet.package.v1", ID: "package:worker/example", Name: "Example", SourceKind: "system",
			Roles: []PackageRole{PackageRoleWorker}, Status: "available", ObservedByPackageID: "package:organizer/xalletd", ObservedAt: now,
		}},
		Workers: []HostRuntimeWorker{{
			Schema: "xallet.pack.worker.v1", ID: "worker:example", PackageID: "package:worker/example",
			Status: "running", Ownership: "managed", ObservedByPackageID: "package:organizer/xalletd", ObservedAt: now,
		}},
	}
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	snapshot, err := control.ComputerGraphSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision == 0 || len(snapshot.Vertices) != 3 {
		t.Fatalf("expected Computer marker, Package, and Worker Pack in CTX, got %#v", snapshot)
	}
	observed, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(observed.Packages) != 1 || observed.Packages[0].SourceKind != "system" || len(observed.Workers) != 1 {
		t.Fatalf("CTX overlay lost runtime observation metadata: %#v", observed)
	}
	if err := control.Close(); err != nil {
		t.Fatal(err)
	}

	// The normalized observation envelope is the deterministic repair source
	// if Xallet stops between its inventory write and CTX projection.
	if err := os.Remove(ComputerGraphPath(statePath)); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.ControlPlane().Close() })
	repaired, err := restarted.ControlPlane().ComputerGraphSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if repaired.Revision == 0 || len(repaired.Vertices) != 3 {
		t.Fatalf("startup did not repair CTX from the durable inventory envelope: %#v", repaired)
	}
}

func TestCTXOverlayPreservesRuntimeOnlyInstallationRelationships(t *testing.T) {
	store, control := newRoutingTestStore(t)
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	inventory := HostRuntimeInventory{
		NodeID: identity.NodeID, ObservedAt: now,
		Packages: []HostRuntimePackage{{
			ID: "package:manager/installer", Roles: []PackageRole{PackageRoleManager}, ObservedAt: now,
		}},
		Installations: []HostRuntimeInstallation{{
			ID: "installation:python", PackageID: "package:manager/installer", Name: "Python", Status: "installed", ObservedAt: now,
		}},
		Relations: []HostRuntimeRelation{{
			From: "package:manager/installer", To: "installation:python", Kind: packageRelationProvides, Evidence: []string{"installer.inventory"}, ObservedAt: now,
		}},
	}
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	observed, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(observed.Relations) != 1 || observed.Relations[0].To != "installation:python" || len(observed.Relations[0].Evidence) != 1 {
		t.Fatalf("CTX overlay removed runtime-only installation relationship: %#v", observed.Relations)
	}
}
