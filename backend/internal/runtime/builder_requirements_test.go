package runtime

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBuilderRequirementsRuntimeResolvesBuilderPackageThroughKernel(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-builder", DisplayName: "Builder Entity"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	inventory.Packages = append(inventory.Packages, HostRuntimePackage{
		Schema: "xallet.runtime.package.v1", ID: "package:builder/go", Name: "Go",
		Roles: []PackageRole{PackageRoleBuilder}, SourceKind: "toolchain", Version: "1.24.0",
		Capabilities: []string{"runtime.builder-test"}, Ownership: "observed", Status: "available", ObservedAt: now,
	})
	inventory.ObservedAt = now
	inventory.Computer.Health.InventoryFresh = true
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	state, err := control.BuilderRequirementsRuntime([]PocketBuilderRequirement{{Capability: "runtime.builder-test", Version: ">=1.24"}})
	if err != nil {
		t.Fatal(err)
	}
	if state.Status != "ready" || len(state.Resolutions) != 1 || state.Resolutions[0].Resolution.SelectedPackageID != "package:builder/go" || state.Resolutions[0].Resolution.SelectedNodeID != inventory.NodeID {
		t.Fatalf("expected kernel Builder Package/Node resolution, got %+v", state)
	}
}
