package runtime

import (
	"context"
	"path/filepath"
	"testing"
)

func TestPocketProvisionLowersToApprovedShellOrganizer(t *testing.T) {
	items, err := normalizePocketItems([]PocketItemInput{{
		ID: "prepare-python", Kind: PocketItemOrganizer,
		Provision: &PocketProvisionSpec{
			Driver: "shell", Package: "python",
			Run:    map[string]LoadScriptVariant{"darwin": {Shell: LoadShellBash, Script: "./install-python.sh"}},
			Verify: PocketProvisionVerification{Builders: []PocketBuilderRequirement{{Capability: "runtime.python"}}},
		},
	}}, nil)
	if err != nil {
		t.Fatalf("normalize Pocket provision: %v", err)
	}
	if len(items) != 1 || items[0].Source != shellOrganizerID || items[0].Provision == nil {
		t.Fatalf("provision did not become a shell Organizer Item: %+v", items)
	}
	configuration, err := parsePocketCommandOrganizerConfiguration(items[0].Configuration)
	if err != nil || len(configuration.Commands) != 1 || configuration.Commands[0].Package != "python" {
		t.Fatalf("unexpected lowered shell configuration: %+v (err=%v)", configuration, err)
	}
}

func TestPocketProvisionRejectsNonOrganizerAndUnverifiedScripts(t *testing.T) {
	_, err := normalizePocketItems([]PocketItemInput{{
		ID: "worker", Kind: PocketItemWorker,
		Provision: &PocketProvisionSpec{Driver: "shell", Package: "python", Run: map[string]LoadScriptVariant{"darwin": {Script: "true"}}},
	}}, nil)
	if err == nil {
		t.Fatal("expected Worker provision to be rejected")
	}
	_, err = normalizePocketItems([]PocketItemInput{{
		ID: "prepare", Kind: PocketItemOrganizer,
		Provision: &PocketProvisionSpec{Driver: "shell", Package: "python", Run: map[string]LoadScriptVariant{"darwin": {Script: "true"}}},
	}}, nil)
	if err == nil {
		t.Fatal("expected provision without Builder verification to be rejected")
	}
}

func TestPocketCommandOrganizerRequiresApprovalThenVerifiesBuilderPackage(t *testing.T) {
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
	// Hide the already observed Go runtime so the first reconciliation proves
	// that the command is approval-gated. A subsequent refresh re-observes it.
	inventory.Packages = nil
	inventory.Workers = nil
	inventory.Installations = nil
	inventory.Relations = nil
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("apply inventory: %v", err)
	}
	pocketID := "550e8400-e29b-41d4-a716-446655440099"
	pocket, err := store.UpsertPocket(PocketInput{ID: pocketID, Items: []PocketItemInput{{
		ID: "prepare-go", Kind: PocketItemOrganizer, Source: shellOrganizerID, DesiredStatus: string(StatusRunning),
		Configuration: map[string]any{
			"commands": []any{map[string]any{
				"id": "prepare", "run": map[string]any{"default": map[string]any{"shell": "sh", "script": "printf prepared"}},
			}},
			"verify": map[string]any{"builders": []any{"runtime.go"}},
		},
	}}})
	if err != nil {
		t.Fatalf("upsert command organizer: %v", err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatalf("reconcile pending command organizer: %v", err)
	}
	view, _ := store.GetPocketView(pocketID)
	state := organizerItemState(view, "prepare-go")
	if state.Status != StatusApprovalRequired || state.ApprovalAction != "execute" || state.ApprovalStatus != OrganizerApprovalPending || state.ComputerNodeID == "" || len(state.ManagerPackageIDs) != 0 {
		t.Fatalf("expected approval-gated Computer command state, got %+v", state)
	}
	if _, err := store.DecidePocketItemOrganizerApproval(pocketID, "prepare-go", state.ApprovalID, true); err != nil {
		t.Fatalf("approve command organizer: %v", err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocketID); err != nil {
		t.Fatalf("reconcile approved command organizer: %v", err)
	}
	view, _ = store.GetPocketView(pocketID)
	state = organizerItemState(view, "prepare-go")
	if state.Status != StatusRunning || state.Observation.ReadyCount != 1 || len(state.ManagerPackageIDs) != 0 {
		t.Fatalf("expected verified command organizer state, got %+v", state)
	}
	entries, err := control.ListAudit()
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	for _, entry := range entries {
		if entry.Kind == "POCKET_ORGANIZER_COMMANDS_EXECUTED" && entry.ResourceID == pocketID {
			return
		}
	}
	t.Fatalf("missing command execution audit: %+v", entries)
}

func TestOrganizerPausedLoadPublishesComputerObservation(t *testing.T) {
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
	pocket, err := store.UpsertPocket(PocketInput{ID: "550e8400-e29b-41d4-a716-446655440098", Items: []PocketItemInput{
		{ID: "prepare", Kind: PocketItemOrganizer, Source: shellOrganizerID, DesiredStatus: string(StatusStopped), Configuration: map[string]any{
			"commands": []any{map[string]any{"id": "prepare", "run": map[string]any{"default": map[string]any{"shell": "sh", "script": "true"}}}},
			"verify":   map[string]any{"builders": []any{"runtime.go"}},
		}},
		{ID: "worker", Kind: PocketItemVirtualizer, Organizer: "prepare", DesiredStatus: string(StatusRunning), Runner: string(HypervisorQEMU)},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MaterializePocketItems(); err != nil {
		t.Fatal(err)
	}
	view, ok := store.GetPocketView(pocket.PocketID)
	if !ok || len(view.Loads) != 1 {
		t.Fatalf("expected one dependent Load, view=%+v", view)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	loads, err := control.ListComputerLoadViews(inventory.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loads) != 1 || loads[0].LoadID != view.Loads[0].LoadID || loads[0].Status != StatusApprovalRequired || loads[0].PlacementState != ComputerLoadPlacementUnplanned {
		t.Fatalf("Organizer-paused Load must be immediately observable: %+v", loads)
	}
}

func TestPocketCommandOrganizerRejectsMissingVerificationAndUnknownShell(t *testing.T) {
	for _, configuration := range []map[string]any{
		{"commands": []any{map[string]any{"id": "run", "run": map[string]any{"default": map[string]any{"shell": "sh", "script": "true"}}}}},
		{"commands": []any{map[string]any{"id": "run", "run": map[string]any{"default": map[string]any{"shell": "fish", "script": "true"}}}}, "verify": map[string]any{"builders": []any{"runtime.go"}}},
	} {
		if _, err := parsePocketCommandOrganizerConfiguration(configuration); err == nil {
			t.Fatalf("expected invalid command configuration to be rejected: %+v", configuration)
		}
	}
}

func TestPocketCommandOrganizerAcceptsWindowsCMD(t *testing.T) {
	configuration, err := parsePocketCommandOrganizerConfiguration(map[string]any{
		"commands": []any{map[string]any{"id": "install", "run": map[string]any{"windows": map[string]any{"shell": "cmd", "script": "winget install OpenJS.NodeJS"}}}},
		"verify":   map[string]any{"builders": []any{"runtime.node"}},
	})
	if err != nil || configuration.Commands[0].Run["windows"].Shell != LoadShellCMD {
		t.Fatalf("expected cmd Organizer variant, configuration=%+v err=%v", configuration, err)
	}
}

func TestPocketCommandOrganizerDoesNotTreatShellAsManager(t *testing.T) {
	plan, managerIDs, err := pocketCommandOrganizerPlan("pocket", "item", pocketCommandOrganizerConfiguration{
		Commands: []pocketCommandOrganizerCommand{{ID: "command", Run: map[string]LoadScriptVariant{currentHostPlatform(): {Shell: LoadShellZsh, Script: "true"}}}},
		Verify:   pocketCommandOrganizerVerify{Builders: []PocketBuilderRequirement{{Capability: "runtime.go"}}},
	}, nil)
	if err != nil || len(plan.Tasks) != 1 || len(managerIDs) != 0 {
		t.Fatalf("shell Organizer plan should not require a Manager: plan=%+v managers=%v err=%v", plan, managerIDs, err)
	}
}
