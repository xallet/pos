package runtime

import (
	"strings"
	"testing"
	"time"
)

func TestComputerHealthReportsSelectedObserverFailureWithoutProviderDiagnostics(t *testing.T) {
	now := time.Now().UTC()
	inventory := HostRuntimeInventory{
		ObservedAt: now,
		Computer: Computer{
			ObservationWarnings: []string{
				"Package observer unavailable",
				"Packet observer unavailable",
			},
		},
	}

	health := summarizeComputerHealth(inventory, now)
	if health.Status != "degraded" {
		t.Fatalf("observer failure should degrade Computer health, got %+v", health)
	}
	if !containsStringValue(health.Reasons, "Package observer unavailable") ||
		!containsStringValue(health.Reasons, "Packet observer unavailable") {
		t.Fatalf("observer failures were not included in health reasons: %+v", health.Reasons)
	}
	if strings.Contains(strings.Join(health.Reasons, " "), "/") {
		t.Fatalf("health reason unexpectedly contains native diagnostic data: %+v", health.Reasons)
	}
}

func TestCloneHostRuntimeInventoryPreservesObservationWarnings(t *testing.T) {
	inventory := HostRuntimeInventory{Computer: Computer{
		ObservationWarnings: []string{"display observer unavailable"},
	}}
	clone := cloneHostRuntimeInventory(inventory)
	clone.Computer.ObservationWarnings[0] = "changed"
	if inventory.Computer.ObservationWarnings[0] != "display observer unavailable" {
		t.Fatal("observation warnings were not copied defensively")
	}
}
