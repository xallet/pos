package runtime

import (
	"context"
	"os/exec"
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
		Items: []PocketItemInput{{ID: "media", Kind: PocketItemWorker, Source: "ffmpeg", DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "ffmpeg"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	oldLoadID := first.Items[0].LoadIDs[0]

	second, err := store.UpsertPocket(PocketInput{
		ID:    first.PocketID,
		Items: []PocketItemInput{{ID: "media", Kind: PocketItemWorker, Source: "imagemagick", DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "convert"}}},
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

func TestReplicatedPocketIntentMaterializesLoadsInertly(t *testing.T) {
	source := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := source.UpsertPocket(PocketInput{
		ID: "12121212-1212-4212-8212-121212121212",
		Items: []PocketItemInput{{
			ID: "worker", Kind: PocketItemWorker, Source: "worker",
			DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "worker"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	intent := pocketIntentFromRecord(pocket)
	if len(intent.Items[0].LoadIDs) != 0 || intent.Items[0].Runtime != nil || intent.Items[0].State != nil {
		t.Fatalf("replicated intent contains local runtime state: %+v", intent.Items[0])
	}

	target := NewStore(HostDesktop, NewCatalog(nil))
	materialized, err := target.ApplyReplicatedPocketIntent(intent)
	if err != nil {
		t.Fatal(err)
	}
	if len(materialized.Items) != 1 || materialized.Items[0].DesiredStatus != string(StatusRunning) || len(materialized.LoadIDs) != 1 {
		t.Fatalf("portable intent was not preserved: %+v", materialized)
	}
	state, found := target.Get(materialized.LoadIDs[0])
	if !found || state.DesiredStatus != StatusStopped || state.Status != StatusStopped || !strings.Contains(state.Message, "signed placement") {
		t.Fatalf("replicated Load must remain inert until placement command, state=%+v found=%t", state, found)
	}
	target.SetDesiredStatus(materialized.LoadIDs[0], StatusRunning)
	if _, err := target.ApplyReplicatedPocketIntent(intent); err != nil {
		t.Fatal(err)
	}
	state, _ = target.Get(materialized.LoadIDs[0])
	if state.DesiredStatus != StatusRunning {
		t.Fatalf("repeated intent replication must not interrupt an authorized Load, state=%+v", state)
	}
}

func TestRemotePocketCommandAdmitsItsPortableIntentBeforeActivation(t *testing.T) {
	service := Manifest{
		ID: "24242424-2424-4242-8242-242424242424", ServiceID: "remote-worker",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: "example/remote-worker:1",
		}}},
	}
	catalog := NewCatalog([]Manifest{service})
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	source := NewStore(HostDesktop, catalog)
	pocket, err := source.UpsertPocket(PocketInput{ID: "34343434-3434-4343-8343-343434343434", Items: []PocketItemInput{{
		ID: "worker", Kind: PocketItemWorker, Source: service.ServiceID, DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	intent := pocketIntentFromRecord(pocket)
	item := intent.Items[0]
	placement := LoadPlacement{
		LoadID: pocket.Items[0].LoadIDs[0], PocketID: intent.PocketID,
		ServiceID: service.ServiceID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned,
	}
	if err := server.admitRemotePocketIntent(placement, true, nil); err == nil {
		t.Fatal("expected missing Pocket intent to block the remote command")
	}
	if err := server.admitRemotePocketIntent(placement, true, &intent); err != nil {
		t.Fatalf("admit signed Pocket intent: %v", err)
	}
	state, found := store.Get(placement.LoadID)
	if !found || state.DesiredStatus != StatusStopped {
		t.Fatalf("admitted remote Pocket Load must be inert before activation: %+v", state)
	}
	pocketID, loadedItem, found := store.loadPocketContext(placement.LoadID)
	if !found || pocketID != intent.PocketID || loadedItem.ID != item.ID {
		t.Fatalf("remote Load lost Pocket Item context: pocket=%s item=%+v found=%t", pocketID, loadedItem, found)
	}
}

func TestPocketItemRemovalHidesLoadAndRetiresRuntimeState(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	first, err := store.UpsertPocket(PocketInput{
		ID:    "22222222-2222-4222-8222-222222222222",
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemWorker, Source: "worker", DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "worker"}}},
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
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemWorker, Replicas: 2, Source: "worker", DesiredStatus: string(StatusRunning)}},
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
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemWorker, Replicas: 3, Source: "worker", DesiredStatus: string(StatusRunning)}},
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
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemWorker, Replicas: 1, Source: "worker", DesiredStatus: string(StatusRunning)}},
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

func TestHostPackageAdapterUsesSharedInstallerActions(t *testing.T) {
	var command string
	var args []string
	adapter := HostPackageAdapter{
		LookPath: func(binary string) (string, error) {
			if binary == "brew" {
				return "/opt/homebrew/bin/brew", nil
			}
			return "", exec.ErrNotFound
		},
		Run: func(_ context.Context, value string, values []string) ([]byte, error) {
			command = value
			args = append([]string(nil), values...)
			return nil, nil
		},
	}
	if err := adapter.Install(context.Background(), "homebrew", PocketPackage{Name: "python@3.12"}); err != nil {
		t.Fatal(err)
	}
	if command != "brew" || strings.Join(args, "|") != "install|python@3.12" {
		t.Fatalf("unexpected shared installer action command=%q args=%v", command, args)
	}
}

func TestPackageDriverIsRejectedOutsideOrganizerServices(t *testing.T) {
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
