package runtime

import (
	"context"
	"testing"
)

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
