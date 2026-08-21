package runtime

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestPocketBuilderRequirementAcceptsConciseVersionedSyntax(t *testing.T) {
	var requirement PocketBuilderRequirement
	if err := json.Unmarshal([]byte(`"runtime.python>=3.12"`), &requirement); err != nil {
		t.Fatalf("decode concise requirement: %v", err)
	}
	value, err := normalizePocketBuilderRequirement(requirement)
	if err != nil || value.Capability != "runtime.python" || value.Version != ">=3.12" {
		t.Fatalf("normalized requirement=%+v err=%v", value, err)
	}
	if !packageVersionMatches("Python 3.12.4", value.Version) || packageVersionMatches("Python 3.11.9", value.Version) {
		t.Fatal("unexpected layer version matching")
	}
}

func TestPocketBuilderRequirementAcceptsExecutionFoundationCapabilities(t *testing.T) {
	for _, capability := range []string{"oci.containers", "virtualization.linux"} {
		value, err := normalizePocketBuilderRequirement(PocketBuilderRequirement{Capability: capability})
		if err != nil || value.Capability != capability {
			t.Fatalf("normalize %q = %+v, %v", capability, value, err)
		}
	}
	if _, err := normalizePocketBuilderRequirement(PocketBuilderRequirement{Capability: "browser.context"}); err == nil {
		t.Fatal("browser context is not a portable Layer requirement")
	}
}

func TestOCILayerRequirementResolvesThroughComputerManager(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory([]EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy", Version: "5.4.0", ObservedAt: time.Now().UTC()}})
	if err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	state, err := control.BuilderRequirementsRuntime([]PocketBuilderRequirement{{Capability: "oci.containers"}})
	if err != nil || state.Status != "ready" || len(state.Candidates) != 1 {
		t.Fatalf("resolve OCI Layer = %+v, %v", state, err)
	}
	candidate := state.Candidates[0]
	if candidate.ManagerID != "" || candidate.PackageID != ociPackageID(EnginePodman) || candidate.ComputerNodeID != inventory.NodeID {
		t.Fatalf("unexpected OCI Layer candidate: %+v", candidate)
	}
}

func TestLayerRequirementDoesNotResolveFromStaleComputerInventory(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatal(err)
	}
	inventory.Packages = []HostRuntimePackage{{Schema: "xallet.runtime.package.v1", ID: toolchainPackageID("python"), Name: "Python", Kind: "interpreter", Version: "3.12.4", Capabilities: []string{"runtime.python"}, ObservedAt: time.Now().UTC()}}
	inventory.ObservedAt = time.Now().UTC().Add(-runtimeInventoryFreshness - time.Second)
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	state, err := control.BuilderRequirementsRuntime([]PocketBuilderRequirement{{Capability: "runtime.python", Version: ">=3.12"}})
	if err != nil || state.Status != string(StatusBlocked) || state.Message != "Computer inventory is stale; required Layers cannot be resolved" || len(state.Candidates) != 0 {
		t.Fatalf("stale Layer resolution must be blocked: state=%+v err=%v", state, err)
	}
}

func TestLayerUseBlocksMissingCompatibleComputerLayer(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	inventory.Packages = []HostRuntimePackage{{Schema: "xallet.runtime.package.v1", ID: toolchainPackageID("python"), Name: "Python", Kind: "interpreter", Version: "Python 3.11.9", Capabilities: []string{"runtime.python"}, ObservedAt: time.Now().UTC()}}
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("apply test inventory: %v", err)
	}
	pocketID := "550e8400-e29b-41d4-a716-446655440001"
	pocket, err := store.UpsertPocket(PocketInput{ID: pocketID, Items: []PocketItemInput{{ID: "worker", Kind: PocketItemLayer, Source: "worker", DesiredStatus: "running", Uses: PocketItemUses{Layers: []PocketBuilderRequirement{{Capability: "runtime.python", Version: ">=3.12"}}}}}})
	if err != nil {
		t.Fatalf("upsert pocket: %v", err)
	}
	state, err := control.BuilderUseRuntime(pocketID, "worker")
	if err != nil || state.Status != string(StatusBlocked) {
		t.Fatalf("incompatible layer state=%+v err=%v", state, err)
	}
	if err := store.MaterializePocketItems(); err != nil {
		t.Fatalf("materialize pocket: %v", err)
	}
	view, ok := store.GetPocketView(pocketID)
	if !ok || len(view.Loads) != 1 {
		t.Fatalf("missing materialized load: %+v", view)
	}
	load, ok := store.GetRuntimeManifest(view.Loads[0].LoadID)
	if !ok {
		t.Fatal("missing manifest")
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	// Preserve the intentionally incompatible Layer fixture. Continuous host
	// inventory refresh is exercised by the Computer monitor tests.
	supervisor.lastComputerRefresh = supervisor.now()
	supervisor.ReconcileOnce(t.Context(), NewCatalog(nil))
	if observed, _ := store.Get(load.ID); observed.Status != StatusBlocked {
		t.Fatalf("missing layer load status=%s", observed.Status)
	}
	_ = pocket
}

func TestLinkToolchainPackagesRequiresPackageAndBinaryEvidence(t *testing.T) {
	layers, relations := linkToolchainPackages([]HostRuntimePackage{{ID: toolchainPackageID("python"), Kind: "interpreter"}}, []HostRuntimeInstallation{{ID: "package:homebrew/python@3.12", Name: "python@3.12", ManagerID: "manager:homebrew"}}, time.Now().UTC())
	if layers[0].ManagerID != "manager:homebrew" || len(relations) != 1 || relations[0].To != layers[0].ID {
		t.Fatalf("toolchain package relation: layers=%+v relations=%+v", layers, relations)
	}
}
