package kernel

import "testing"

func TestPocketValidatesCoreUsesAndDerivesLoads(t *testing.T) {
	pocket := Pocket{ID: "pocket:browser", Items: []PocketItem{
		{ID: "private", Kind: PocketItemNetwork, Group: PocketItemGroupCore},
		{ID: "browser", Kind: PocketItemContainer, Group: PocketItemGroupEdge, DesiredStatus: "running", Uses: []PocketUse{{Kind: PocketItemNetwork, Target: "private"}}},
		{ID: "profile", Kind: PocketItemStorage, Group: PocketItemGroupCore},
		{ID: "organizer", Kind: PocketItemOrganizer, Group: PocketItemGroupEdge},
	}}
	loads, err := pocket.MaterializedLoadIntents()
	if err != nil {
		t.Fatal(err)
	}
	if len(loads) != 1 || loads[0].ID != "pocket:browser:browser" || loads[0].Kind != PocketItemContainer || loads[0].DesiredStatus != "running" {
		t.Fatalf("unexpected materialized Loads: %+v", loads)
	}
}

func TestPocketRejectsNonCoreUseAndInvalidGroup(t *testing.T) {
	for _, pocket := range []Pocket{
		{ID: "pocket:bad-use", Items: []PocketItem{
			{ID: "worker", Kind: PocketItemWorker, Group: PocketItemGroupEdge},
			{ID: "other", Kind: PocketItemWorker, Group: PocketItemGroupEdge, Uses: []PocketUse{{Kind: PocketItemWorker, Target: "worker"}}},
		}},
		{ID: "pocket:bad-group", Items: []PocketItem{{ID: "network", Kind: PocketItemNetwork, Group: PocketItemGroupEdge}}},
	} {
		if err := pocket.Validate(); err == nil {
			t.Fatalf("invalid Pocket was accepted: %+v", pocket)
		}
	}
}
