package runtime

import (
	"context"
	"strings"
	"testing"
)

func TestNormalizePocketItemsRejectsPackageAndProcessKinds(t *testing.T) {
	for _, kind := range []PocketItemKind{"package", "process", "capability"} {
		if _, err := normalizePocketItems([]PocketItemInput{{ID: "legacy", Kind: kind}}, nil); err == nil {
			t.Fatalf("expected legacy Item kind %q to be rejected", kind)
		}
	}
}

func TestPocketItemChangeReplacesLoadAndStopsPreviousLoad(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	first, err := store.UpsertPocket(PocketInput{
		ID:    "11111111-1111-4111-8111-111111111111",
		Items: []PocketItemInput{{ID: "media", Kind: PocketItemLayer, Source: "ffmpeg", DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "ffmpeg"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	oldLoadID := first.Items[0].LoadIDs[0]

	second, err := store.UpsertPocket(PocketInput{
		ID:    first.PocketID,
		Items: []PocketItemInput{{ID: "media", Kind: PocketItemLayer, Source: "imagemagick", DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "convert"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	newLoadID := second.Items[0].LoadIDs[0]
	if oldLoadID == newLoadID {
		t.Fatalf("expected changed item to receive a replacement load, got %q", newLoadID)
	}
	oldState, ok := store.Get(oldLoadID)
	if !ok || oldState.DesiredStatus != StatusStopped {
		t.Fatalf("expected previous load to be retired, state=%+v found=%t", oldState, ok)
	}
	if _, ok := store.Get(newLoadID); !ok {
		t.Fatalf("expected replacement load state to exist")
	}
}

func TestPocketItemRemovalHidesLoadAndRetiresRuntimeState(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	first, err := store.UpsertPocket(PocketInput{
		ID:    "22222222-2222-4222-8222-222222222222",
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemLayer, Source: "worker", DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "worker"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	loadID := first.Items[0].LoadIDs[0]

	updated, err := store.UpsertPocket(PocketInput{ID: first.PocketID, Items: []PocketItemInput{}})
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Items) != 0 || len(updated.LoadIDs) != 0 {
		t.Fatalf("expected removed item and load to leave the pocket, got %+v", updated)
	}
	state, ok := store.Get(loadID)
	if !ok || state.DesiredStatus != StatusStopped {
		t.Fatalf("expected removed load to converge to stopped, state=%+v found=%t", state, ok)
	}
}

func TestPocketItemReplicaScalingPreservesExistingLoads(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	first, err := store.UpsertPocket(PocketInput{
		ID:    "33333333-3333-4333-8333-333333333333",
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemLayer, Replicas: 2, Source: "worker", DesiredStatus: string(StatusRunning)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items[0].LoadIDs) != 2 {
		t.Fatalf("expected two replicas, got %+v", first.Items[0].LoadIDs)
	}
	firstReplica := first.Items[0].LoadIDs[0]
	secondReplica := first.Items[0].LoadIDs[1]

	second, err := store.UpsertPocket(PocketInput{
		ID:    first.PocketID,
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemLayer, Replicas: 3, Source: "worker", DesiredStatus: string(StatusRunning)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items[0].LoadIDs) != 3 || second.Items[0].LoadIDs[0] != firstReplica || second.Items[0].LoadIDs[1] != secondReplica {
		t.Fatalf("expected existing replicas to remain stable, got %+v", second.Items[0].LoadIDs)
	}
	thirdLoad := second.Items[0].LoadIDs[2]

	third, err := store.UpsertPocket(PocketInput{
		ID:    first.PocketID,
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemLayer, Replicas: 1, Source: "worker", DesiredStatus: string(StatusRunning)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Items[0].LoadIDs) != 1 || third.Items[0].LoadIDs[0] != firstReplica {
		t.Fatalf("expected scale-down to retain replica one, got %+v", third.Items[0].LoadIDs)
	}
	for _, loadID := range []string{secondReplica, thirdLoad} {
		state, ok := store.Get(loadID)
		if !ok || state.DesiredStatus != StatusStopped {
			t.Fatalf("expected retired replica %s to be stopped, state=%+v found=%t", loadID, state, ok)
		}
	}
}

type fakePackageAdapter struct {
	installed bool
	verified  bool
	managerID string
}

func (f *fakePackageAdapter) Verify(context.Context, string, string, string) (bool, error) {
	return f.verified, nil
}

func (f *fakePackageAdapter) Install(_ context.Context, managerID string, _ PocketPackage) error {
	f.installed = true
	f.verified = true
	f.managerID = managerID
	return nil
}

func TestHostLoadTaskAdapterInstallsOnlyAfterApproval(t *testing.T) {
	adapter := &fakePackageAdapter{}
	taskAdapter := hostLoadTaskAdapter{Package: adapter}

	result, err := taskAdapter.Execute(context.Background(), LoadTask{Action: LoadTaskInstallPackage, Package: "ffmpeg", Binary: "ffmpeg", Approval: "required"})
	if err != nil || result.Status != LoadTaskApprovalRequired || adapter.installed {
		t.Fatalf("expected approval gate, result=%+v installed=%t err=%v", result, adapter.installed, err)
	}

	result, err = taskAdapter.Execute(context.Background(), LoadTask{Action: LoadTaskInstallPackage, Package: "ffmpeg", Binary: "ffmpeg", Approval: "approved"})
	if err != nil || result.Status != LoadTaskReady || !adapter.installed {
		t.Fatalf("expected approved installation, result=%+v installed=%t err=%v", result, adapter.installed, err)
	}
}

func TestPocketSetupInstallsPackagesWithoutMaterializingLoads(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	adapter := &fakePackageAdapter{}
	supervisor.SetPackageAdapter(adapter)
	pocket, err := store.UpsertPocket(PocketInput{ID: "44444444-4444-4444-8444-444444444444", Setup: &PocketSetup{Managers: []PocketManager{{ID: "homebrew", Packages: []PocketPackage{{Name: "ffmpeg"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	view, _ := store.GetPocketView(pocket.PocketID)
	if len(view.Loads) != 0 || view.Setup.Managers[0].Packages[0].Status != PocketPackageApprovalRequired || view.Setup.ManagerStates["homebrew"].Status != PocketManagerStateApprovalRequired || adapter.installed {
		t.Fatalf("expected package inventory approval state without a Load, view=%+v installed=%t", view, adapter.installed)
	}

	pocket, err = store.UpsertPocket(PocketInput{ID: pocket.PocketID, Setup: &PocketSetup{Managers: []PocketManager{{ID: "homebrew", Packages: []PocketPackage{{Name: "ffmpeg", Approval: "approved"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatal(err)
	}
	view, _ = store.GetPocketView(pocket.PocketID)
	if view.Setup.Managers[0].Packages[0].Status != PocketPackageInstalled || view.Setup.ManagerStates["homebrew"].Status != PocketManagerStateReady || !adapter.installed || adapter.managerID != "homebrew" {
		t.Fatalf("expected approved manager package installation, view=%+v adapter=%+v", view, adapter)
	}
}

func TestShellManagerUsesExplicitBootstrapCommand(t *testing.T) {
	var command string
	var args []string
	adapter := HostPackageAdapter{
		Run: func(_ context.Context, value string, values []string) ([]byte, error) {
			command = value
			args = append([]string(nil), values...)
			return nil, nil
		},
	}
	packageSpec := PocketPackage{
		Name: "Homebrew", Binary: "brew",
		Install: &PocketPackageInstall{Command: "/bin/bash", Args: []string{"-lc", "install-homebrew"}},
	}
	if err := adapter.Install(context.Background(), "shell", packageSpec); err != nil {
		t.Fatal(err)
	}
	if command != "/bin/bash" || strings.Join(args, "|") != "-lc|install-homebrew" {
		t.Fatalf("expected explicit bootstrap recipe, command=%q args=%v", command, args)
	}
}

func TestShellManagerRequiresBootstrapCommand(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	_, err := store.UpsertPocket(PocketInput{Setup: &PocketSetup{Managers: []PocketManager{{
		ID: "shell", Packages: []PocketPackage{{Name: "Homebrew", Binary: "brew"}},
	}}}})
	if err == nil || !strings.Contains(err.Error(), "shell manager packages require an install command") {
		t.Fatalf("expected shell bootstrap validation error, got %v", err)
	}
}

func TestPackageDriverIsRejectedOutsidePocketSetup(t *testing.T) {
	manifest := Manifest{
		ID:        "55555555-5555-4555-8555-555555555555",
		ServiceID: "ffmpeg",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverKind("package")}},
		},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{manifest}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	if _, err := supervisor.SetDesired(manifest, StatusRunning); err == nil {
		t.Fatal("expected legacy package driver to be rejected")
	}
	if err := validateRegistryRunner("legacy", RegistryRunner{Driver: "package"}); err == nil {
		t.Fatal("expected legacy package registry runner to be rejected")
	}
}
