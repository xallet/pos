package runtime

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveLocalOCIContainerRuntimeUsesComputerRuntimeLayer(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory([]EngineInventory{{
		EngineID: EnginePodman, Available: true, Health: "healthy", Version: "5.4.0", ObservedAt: time.Now().UTC(),
	}})
	if err != nil {
		t.Fatalf("publish Computer inventory: %v", err)
	}
	resolved, err := control.ResolveLocalOCIContainerRuntime(EnginePodman)
	if err != nil {
		t.Fatalf("resolve container runtime: %v", err)
	}
	if resolved.Status != "ready" ||
		resolved.ComputerNodeID != inventory.NodeID ||
		resolved.PackageID != ociPackageID(EnginePodman) ||
		resolved.EngineID != EnginePodman {
		t.Fatalf("unexpected OCI container execution resolution: %+v", resolved)
	}
	if resolved.Resolution.Status != "resolved" || resolved.Resolution.SelectedPackageID != resolved.PackageID || len(resolved.Resolution.Steps) < 4 {
		t.Fatalf("OCI resolution trail was not retained: %+v", resolved.Resolution)
	}
}

func TestResolveLocalOCIContainerRuntimeRejectsStaleComputerInventory(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy"}})
	if err != nil {
		t.Fatal(err)
	}
	inventory.ObservedAt = time.Now().UTC().Add(-runtimeInventoryFreshness - time.Second)
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	if _, err := control.ResolveLocalOCIContainerRuntime(EnginePodman); err == nil || !strings.Contains(err.Error(), "Computer inventory is stale") {
		t.Fatalf("stale Computer inventory must not resolve OCI runtime: %v", err)
	}
}

func TestPocketCompositionBlocksUntilComputerOCIExecutionFoundationExists(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatalf("publish initial Computer inventory: %v", err)
	}
	pocket, err := store.UpsertPocket(PocketInput{
		ID:          "550e8400-e29b-41d4-a716-446655440010",
		Composition: &PocketComposition{},
		Items: []PocketItemInput{{
			ID: "api", Kind: PocketItemContainer, Image: "example/api:1", DesiredStatus: string(StatusRunning),
		}},
	})
	if err != nil {
		t.Fatalf("upsert Pocket: %v", err)
	}
	docker := EngineInventory{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}, ObservedAt: time.Now().UTC()}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetOCIRuntime(NewEngineRegistry(staticEngineProbe{inventory: docker}), NewContainerEngineRegistry())
	if err := supervisor.reconcilePocketComposition(t.Context(), pocket); err != nil {
		t.Fatalf("reconcile missing OCI foundation: %v", err)
	}
	blocked, found := store.GetPocketRecord(pocket.PocketID)
	if !found || blocked.ApplicationID != "" || blocked.Items[0].Runtime == nil || blocked.Items[0].Runtime.Container == nil || blocked.Items[0].Runtime.Container.Status != string(StatusBlocked) {
		t.Fatalf("expected unmaterialized blocked container Item, got %+v", blocked)
	}

	if _, err := control.PublishLocalRuntimeInventory([]EngineInventory{docker}); err != nil {
		t.Fatalf("publish Docker Computer inventory: %v", err)
	}
	if err := supervisor.reconcilePocketComposition(t.Context(), blocked); err != nil {
		t.Fatalf("reconcile available OCI foundation: %v", err)
	}
	ready, found := store.GetPocketRecord(pocket.PocketID)
	if !found || ready.ApplicationID == "" || ready.Items[0].Runtime == nil || ready.Items[0].Runtime.Container == nil {
		t.Fatalf("expected materialized resolved Pocket, got %+v", ready)
	}
	execution := ready.Items[0].Runtime.Container
	if execution.Status != "ready" || execution.PackageID != ociPackageID(EngineDocker) || execution.EngineID != EngineDocker {
		t.Fatalf("unexpected resolved container runtime: %+v", execution)
	}
}

func TestValidateLocalOCIResourceCapacityRejectsKnownImpossibleLimit(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}})
	if err != nil {
		t.Fatal(err)
	}
	inventory.Computer.CPUCount = 2
	inventory.Computer.CPUCapacity = 2
	inventory.Computer.MemoryCapacityBytes = 2 * 1024 * 1024 * 1024
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	if err := control.ValidateLocalOCIResourceCapacity(ResourceSpec{CPUs: "4", Memory: "4GiB"}); err == nil || !strings.Contains(err.Error(), "requested CPU limit") {
		t.Fatalf("local Computer must reject impossible OCI capacity: %v", err)
	}
	if err := control.ValidateLocalOCIResourceCapacity(ResourceSpec{CPUs: "1", Memory: "1GiB"}); err != nil {
		t.Fatalf("local Computer must accept compatible OCI capacity: %v", err)
	}
}
