package runtime

import (
	"testing"
	"time"
)

func TestFutureDatedObservationsAreNotFresh(t *testing.T) {
	now := time.Date(2026, time.August, 18, 12, 0, 0, 0, time.UTC)
	future := now.Add(maxObservedClockSkew + time.Second)
	if observedAtFresh(future, now, runtimeInventoryFreshness) {
		t.Fatal("future-dated observation must not be fresh")
	}
	if loadObservationFresh(LoadObservation{ObservedAt: future}, now, loadObservationFailover) {
		t.Fatal("future-dated Load observation must not block recovery")
	}
	if linkContextObservedFresh(future, now) {
		t.Fatal("future-dated Link context must not be eligible")
	}
	if !observedAtFresh(now.Add(maxObservedClockSkew), now, runtimeInventoryFreshness) {
		t.Fatal("observation at the allowed clock-skew boundary must remain fresh")
	}
}

func TestFutureDatedComputerInventoryAndLinkContextBecomeInvalid(t *testing.T) {
	now := time.Date(2026, time.August, 18, 12, 0, 0, 0, time.UTC)
	future := now.Add(maxObservedClockSkew + time.Second)
	health := summarizeComputerHealth(HostRuntimeInventory{ObservedAt: future}, now)
	if health.Status != "stale" || health.InventoryFresh || health.PlacementReady || len(health.Reasons) != 1 || health.Reasons[0] != "runtime inventory timestamp is too far in the future" {
		t.Fatalf("future-dated Computer inventory must be invalid: %+v", health)
	}
	inventory := HostRuntimeInventory{Computer: Computer{LinkContexts: []ComputerLinkContext{{ID: "link-context", Status: "available", ObservedAt: future}}}}
	if stale := markStaleLinkContexts(&inventory, now); len(stale) != 1 || inventory.Computer.LinkContexts[0].Status != "stale" {
		t.Fatalf("future-dated Link context must become stale: contexts=%+v stale=%v", inventory.Computer.LinkContexts, stale)
	}
}
