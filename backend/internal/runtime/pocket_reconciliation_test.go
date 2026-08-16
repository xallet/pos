package runtime

import (
	"context"
	"testing"
)

func TestNormalizePocketItemsCanonicalizesLegacyProcessToLayer(t *testing.T) {
	items, err := normalizePocketItems([]PocketItemInput{{ID: "worker", Kind: PocketItemProcess}})
	if err != nil {
		t.Fatalf("normalize legacy process item: %v", err)
	}
	if len(items) != 1 || items[0].Kind != PocketItemLayer {
		t.Fatalf("expected canonical layer item, got %+v", items)
	}
}

func TestPocketItemChangeReplacesLoadAndStopsPreviousLoad(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	first, err := store.UpsertPocket(PocketInput{
		ID:    "11111111-1111-4111-8111-111111111111",
		Items: []PocketItemInput{{ID: "media", Kind: PocketItemPackage, Source: "ffmpeg", DesiredStatus: string(StatusInstalled)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	oldLoadID := first.Items[0].LoadIDs[0]

	second, err := store.UpsertPocket(PocketInput{
		ID:    first.PocketID,
		Items: []PocketItemInput{{ID: "media", Kind: PocketItemPackage, Source: "imagemagick", DesiredStatus: string(StatusInstalled)}},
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
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemProcess, Source: "worker", DesiredStatus: string(StatusRunning), Configuration: map[string]any{"command": "worker"}}},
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
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemProcess, Replicas: 2, Source: "worker", DesiredStatus: string(StatusRunning)}},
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
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemProcess, Replicas: 3, Source: "worker", DesiredStatus: string(StatusRunning)}},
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
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemProcess, Replicas: 1, Source: "worker", DesiredStatus: string(StatusRunning)}},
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
}

func (f *fakePackageAdapter) Verify(context.Context, string, string) (bool, error) {
	return f.verified, nil
}

func (f *fakePackageAdapter) Install(context.Context, string) error {
	f.installed = true
	f.verified = true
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

func TestPackageLoadReconciliationInstallsOnlyAfterApproval(t *testing.T) {
	manifest := Manifest{
		ID:        "44444444-4444-4444-8444-444444444444",
		ServiceID: "ffmpeg",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverPackage, Package: "ffmpeg", PackageBinary: "ffmpeg"}},
		},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{manifest}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	adapter := &fakePackageAdapter{}
	supervisor.SetPackageAdapter(adapter)
	if _, err := supervisor.SetDesired(manifest, StatusInstalled); err != nil {
		t.Fatal(err)
	}
	supervisor.ReconcileOnce(context.Background(), NewCatalog([]Manifest{manifest}))
	state, _ := store.Get(manifest.ID)
	if state.Status != StatusApprovalRequired || adapter.installed {
		t.Fatalf("expected approval-required package state, state=%+v installed=%t", state, adapter.installed)
	}

	manifest.Hosts[HostDesktop].Driver.PackageApproval = "approved"
	store.RegisterRuntimeManifest(manifest)
	if _, err := supervisor.SetDesired(manifest, StatusInstalled); err != nil {
		t.Fatal(err)
	}
	supervisor.ReconcileOnce(context.Background(), NewCatalog([]Manifest{manifest}))
	state, _ = store.Get(manifest.ID)
	if state.Status != StatusInstalled || !adapter.installed {
		t.Fatalf("expected approved package installation, state=%+v installed=%t", state, adapter.installed)
	}
}
