package runtime

import (
	"testing"

	"github.com/google/uuid"
)

func TestExplicitCompositionRequiresRegistryServicesForEdgeItems(t *testing.T) {
	service := Manifest{ServiceID: "research-worker"}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{service}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetCompositionConfigured(true)

	known, err := store.UpsertPocket(PocketInput{
		ID:    uuid.NewString(),
		Items: []PocketItemInput{{ID: "known", Kind: PocketItemWorker, Source: service.ServiceID, DesiredStatus: string(StatusRunning)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !supervisor.validatePocketItemServices(known) {
		t.Fatal("a registry-backed Service was incorrectly blocked")
	}

	missing, err := store.UpsertPocket(PocketInput{
		ID:    uuid.NewString(),
		Items: []PocketItemInput{{ID: "missing", Kind: PocketItemWorker, Source: "unregistered-worker", DesiredStatus: string(StatusRunning)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if supervisor.validatePocketItemServices(missing) {
		t.Fatal("an unregistered edge Service was accepted")
	}
	if err := supervisor.ReconcilePocket(t.Context(), missing.PocketID); err != nil {
		t.Fatalf("reconcile missing Service Pocket: %v", err)
	}
	loadID := missing.Items[0].LoadIDs[0]
	state, found := store.Get(loadID)
	if !found || state.Status != StatusBlocked || state.Message != `registry Service "unregistered-worker" is unavailable on this runtime` {
		t.Fatalf("missing Service did not produce a durable blocked reason: found=%v state=%+v", found, state)
	}
}

func TestExplicitCompositionKeepsCoreAndFirstClassContractsOutsideServiceLookup(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetCompositionConfigured(true)

	pocket, err := store.UpsertPocket(PocketInput{
		ID: uuid.NewString(),
		Items: []PocketItemInput{
			{ID: "private", Kind: PocketItemNetwork, Mode: "private"},
			{ID: "prepare", Kind: PocketItemOrganizer, Source: shellOrganizerID, Configuration: map[string]any{
				"commands": []any{map[string]any{"id": "prepare", "run": map[string]any{"darwin": map[string]any{"shell": "bash", "script": "true"}}}},
				"verify":   map[string]any{"builders": []any{"runtime.python"}},
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !supervisor.validatePocketItemServices(pocket) {
		t.Fatal("core or Pocket-owned Organizer contract was incorrectly treated as a registry Service")
	}
}
