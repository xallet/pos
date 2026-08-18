package runtime

import "testing"

func TestNormalizePocketCoreMakesLocalResourceScopeExplicit(t *testing.T) {
	values, err := normalizePocketCore([]PocketCore{
		{ID: "native", Kind: PocketCoreNetwork},
		{ID: "gateway", Kind: PocketCoreNetwork, Scope: "xallet"},
		{ID: "host-data", Kind: PocketCoreStorage},
		{ID: "portable-data", Kind: PocketCoreStorage, Class: "transferable-local"},
		{ID: "engine-data", Kind: PocketCoreStorage, Class: "engine-local"},
		{ID: "shared-data", Kind: PocketCoreStorage, Class: "external", Provider: "s3", Reference: "entity-storage/team-data"},
	})
	if err != nil {
		t.Fatalf("normalize cores: %v", err)
	}
	if values[0].Scope != "engine-local" || values[1].Scope != "xallet" {
		t.Fatalf("expected explicit network scopes, got %+v", values[:2])
	}
	if values[2].Class != "local-durable" || values[2].Driver != "xallet-local" || values[2].Scope != "host" || values[2].Access != "single-writer" {
		t.Fatalf("expected explicit host storage contract, got %+v", values[2])
	}
	if values[3].Class != "transferable-local" || values[3].Driver != "xallet-local" || values[3].Scope != "host" {
		t.Fatalf("expected explicit snapshot-transfer storage contract, got %+v", values[3])
	}
	if values[4].Driver != "engine-local" || values[4].Scope != "engine" || values[4].Access != "single-writer" {
		t.Fatalf("expected explicit engine storage contract, got %+v", values[4])
	}
	if values[5].Driver != "external" || values[5].Scope != "provider" || values[5].Provider != "s3" || values[5].Reference != "entity-storage/team-data" || values[5].Lifecycle != "retain" {
		t.Fatalf("expected explicit external storage contract, got %+v", values[5])
	}
}

func TestNormalizePocketCoreRejectsAmbiguousLocalResourceContracts(t *testing.T) {
	for _, value := range []PocketCore{
		{ID: "network", Kind: PocketCoreNetwork, Scope: "entity"},
		{ID: "storage", Kind: PocketCoreStorage, Class: "local-durable", Driver: "engine-local"},
		{ID: "transfer", Kind: PocketCoreStorage, Class: "transferable-local", Scope: "engine"},
		{ID: "external", Kind: PocketCoreStorage, Class: "external", Provider: "s3"},
		{ID: "external-lifecycle", Kind: PocketCoreStorage, Class: "external", Provider: "s3", Reference: "bucket/data", Lifecycle: "application"},
		{ID: "storage-access", Kind: PocketCoreStorage, Access: "many-writers"},
		{ID: "display", Kind: PocketCoreDisplay, Placement: "remote-desktop"},
	} {
		if _, err := normalizePocketCore([]PocketCore{value}); err == nil {
			t.Fatalf("expected invalid local resource contract to be rejected: %+v", value)
		}
	}
}
