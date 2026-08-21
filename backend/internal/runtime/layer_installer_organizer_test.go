package runtime

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestLayerInstallerOrganizerPlansKnownRecipeAndRequiresApproval(t *testing.T) {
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
	inventory.Managers = append(inventory.Managers, HostRuntimeManager{Schema: "xallet.runtime.manager.v1", ID: "manager:homebrew", Name: "Homebrew", ManagerType: "installer", Capabilities: []string{"package.install"}, Ownership: "observed", ObservedAt: time.Now().UTC()})
	inventory.Packages = nil
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("apply inventory: %v", err)
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "550e8400-e29b-41d4-a716-446655440002", Items: []PocketItemInput{
		{ID: "computer-layers", Kind: PocketItemOrganizer, Source: layerInstallerOrganizerID, DesiredStatus: "running", Configuration: map[string]any{"install": []any{"runtime.python>=3.12"}}},
		{ID: "worker", Kind: PocketItemLayer, Source: "worker", Organizer: "computer-layers", DesiredStatus: "running", Uses: PocketItemUses{Layers: []PocketBuilderRequirement{{Capability: "runtime.python", Version: ">=3.12"}}}},
	}})
	if err != nil {
		t.Fatalf("upsert pocket: %v", err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	adapter := &fakePackageAdapter{}
	supervisor.SetPackageAdapter(adapter)
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatalf("reconcile installer: %v", err)
	}
	view, ok := store.GetPocketView(pocket.PocketID)
	if !ok {
		t.Fatal("missing pocket view")
	}
	state := organizerItemState(view, "computer-layers")
	if state.Status != StatusApprovalRequired || state.ApprovalAction != "install" || state.ApprovalStatus != OrganizerApprovalPending || adapter.installed {
		t.Fatalf("unexpected installer state=%+v installed=%t", state, adapter.installed)
	}
	worker := view.Loads[0]
	if observed, ok := store.Get(worker.LoadID); !ok || observed.Status != StatusApprovalRequired {
		t.Fatalf("dependent Item should remain gated by installer approval: %+v found=%t", observed, ok)
	}
}

func TestLayerInstallerRejectsUnknownOrUnavailableRecipes(t *testing.T) {
	if _, ok := layerInstallDefinitionFor("runtime.elixir"); ok {
		t.Fatal("unexpected untrusted recipe")
	}
}

func TestLayerInstallerPrefersRegistryScriptedLoadServiceForCustomLayer(t *testing.T) {
	service := Manifest{
		ID: "service-acme", ServiceID: "xallet.host.acme-cli", Name: "Acme CLI",
		Capabilities: []string{"runtime.acme-cli"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverScriptedLoad, Binary: "acme", Run: map[string]LoadScriptVariant{
				"darwin":  {Shell: LoadShellBash, Script: "brew install acme-cli"},
				"linux":   {Shell: LoadShellBash, Script: "curl -fsSL https://example.test/acme | sh"},
				"windows": {Shell: LoadShellPowerShell, Script: "winget install Acme.CLI"},
			},
		}}},
	}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{service}), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	plan, err := supervisor.planLayerInstall(control, []PocketBuilderRequirement{{Capability: "runtime.acme-cli"}})
	if err != nil {
		t.Fatalf("plan custom service package: %v", err)
	}
	if len(plan) != 1 || plan[0].ServiceID != service.ServiceID || plan[0].Driver == nil || plan[0].Driver.Binary != "acme" {
		t.Fatalf("expected registry scripted-load service plan, got %+v", plan)
	}
	loadPlan, err := scriptedLayerInstallPlan(plan[0].ServiceID, *plan[0].Driver)
	if err != nil || len(loadPlan.Tasks) != 1 || loadPlan.Tasks[0].Action != LoadTaskShellScript || loadPlan.Tasks[0].Approval != "approved" {
		t.Fatalf("expected approved platform script task, plan=%+v err=%v", loadPlan, err)
	}
}

func TestLayerInstallerExecutesApprovedRegistryServiceScript(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	step := layerInstallPlan{
		Requirement: PocketBuilderRequirement{Capability: "runtime.acme-cli"}, ServiceID: "xallet.host.acme-cli",
		Driver: &Driver{Kind: DriverScriptedLoad, Run: map[string]LoadScriptVariant{
			"default": {Shell: LoadShellSH, Script: "printf installed"},
		}},
	}
	if err := supervisor.executeLayerInstallPlan(context.Background(), step); err != nil {
		t.Fatalf("execute approved service script: %v", err)
	}
}
