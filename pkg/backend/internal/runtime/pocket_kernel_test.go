package runtime

import "testing"

func TestUpsertPocketValidatesNeutralKernelIntent(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	_, err := store.UpsertPocket(PocketInput{
		ID:    "56565656-5656-4565-8565-565656565656",
		Items: []PocketItemInput{{ID: "worker", Kind: PocketItemWorker, DesiredStatus: "starting"}},
	})
	if err == nil {
		t.Fatal("expected unsupported Pocket desired status to be rejected by the Kernel contract")
	}
}
