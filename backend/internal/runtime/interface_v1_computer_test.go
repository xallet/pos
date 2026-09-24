package runtime

import (
	"testing"
	"time"

	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
)

func TestV1ComputerDetailProjectsWorkersAndContainersAsPacks(t *testing.T) {
	observedAt := time.Date(2026, time.September, 24, 12, 0, 0, 0, time.UTC)
	entry := ComputerMonitorEntry{NodeID: "computer:one", Platform: "darwin", ObservedAt: observedAt}
	inventory := HostRuntimeInventory{
		Packages: []HostRuntimePackage{
			{ID: "package:manager", Name: "Container manager", Roles: []PackageRole{PackageRoleManager}, ObservedByPackageID: "package:observer", ObservedAt: observedAt},
			{ID: "package:worker", Name: "Example worker", Roles: []PackageRole{PackageRoleWorker}, ObservedByPackageID: "package:observer", ObservedAt: observedAt},
		},
		Workers: []HostRuntimeWorker{{
			ID: "pack:worker", PackageID: "package:worker", ManagerPackageID: "package:manager", ContainerID: "pack:container",
			Status: "running", Health: "healthy", Ownership: "managed", ObservedByPackageID: "package:observer", ObservedAt: observedAt,
		}},
		Containers: []HostRuntimeContainer{{
			ID: "pack:container", ManagerPackageID: "package:manager", Status: "running", Health: "healthy", Ownership: "managed",
			ObservedByPackageID: "package:observer", ObservedAt: observedAt,
		}},
		Packets: []HostRuntimePacket{{
			ID: "packet:network", Kind: packetprotocol.KindNetwork, Name: "Computer network", Status: "available",
			ObservedByPackageID: "package:observer", ObservedAt: observedAt,
		}},
		Relations: []HostRuntimeRelation{
			{From: "package:manager", To: "pack:container", Kind: packageRelationCreates, ObservedByPackageID: "package:observer", ObservedAt: observedAt},
			{From: "pack:container", To: "pack:worker", Kind: packageRelationContains, ObservedByPackageID: "package:observer", ObservedAt: observedAt},
			{From: "pack:container", To: "packet:network", Kind: packageRelationUses, ObservedByPackageID: "package:observer", ObservedAt: observedAt},
			{From: "pack:worker", To: "packet:network", Kind: packageRelationUses, ObservedByPackageID: "package:observer", ObservedAt: observedAt},
		},
		ObservedAt: observedAt,
	}

	detail, err := v1ComputerDetail(entry, inventory)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Packs) != 2 {
		t.Fatalf("expected Worker and Container Packs, got %#v", detail.Packs)
	}
	packs := map[string]V1SoftwarePack{}
	for _, pack := range detail.Packs {
		packs[pack.ID] = pack
	}
	worker := packs["pack:worker"]
	if worker.Kind != "worker" || worker.PackageID != "package:worker" || worker.ParentPackID != "pack:container" {
		t.Fatalf("unexpected Worker Pack projection: %#v", worker)
	}
	container := packs["pack:container"]
	if container.Kind != "container" || container.ManagerPackageID != "package:manager" || container.PackageID != "" {
		t.Fatalf("unexpected Container Pack projection: %#v", container)
	}
	if !hasV1Relation(detail.Relations, "pack:container", "pack:worker", packageRelationContains) ||
		!hasV1Relation(detail.Relations, "pack:container", "packet:network", packageRelationUses) ||
		!hasV1Relation(detail.Relations, "pack:worker", "packet:network", packageRelationUses) {
		t.Fatalf("Pack topology was not preserved: %#v", detail.Relations)
	}
}

func hasV1Relation(relations []V1SoftwareRelation, from, to, kind string) bool {
	for _, relation := range relations {
		if relation.From == from && relation.To == to && relation.Kind == kind {
			return true
		}
	}
	return false
}
