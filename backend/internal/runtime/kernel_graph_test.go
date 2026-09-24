package runtime

import (
	"testing"
	"time"

	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
)

func TestKernelGraphProjectionValidatesPackageWorkerContainerComposition(t *testing.T) {
	now := time.Now().UTC()
	managerID := "package:manager/container"
	builderID := "package:builder/node"
	workerPackageID := "package:worker/site"
	containerID := "container:site"
	workerID := "worker:site"
	packetID := "packet:network:computer"
	inventory := HostRuntimeInventory{
		Packages: []HostRuntimePackage{
			{ID: "package:organizer/computer", Roles: []PackageRole{PackageRoleOrganizer}, ObservedAt: now},
			{ID: managerID, Roles: []PackageRole{PackageRoleManager}, ObservedAt: now},
			{ID: builderID, Roles: []PackageRole{PackageRoleBuilder}, ObservedAt: now},
			{ID: workerPackageID, Roles: []PackageRole{PackageRoleWorker}, ObservedAt: now},
		},
		Containers: []HostRuntimeContainer{{ID: containerID, ManagerPackageID: managerID, Ownership: "managed", ObservedAt: now}},
		Workers:    []HostRuntimeWorker{{ID: workerID, PackageID: workerPackageID, ContainerID: containerID, ObservedAt: now}},
		Packets:    []HostRuntimePacket{{ID: packetID, Kind: packetprotocol.KindNetwork, Status: "available", ObservedAt: now}},
		Relations: []HostRuntimeRelation{
			{From: managerID, To: builderID, Kind: packageRelationHosts},
			{From: builderID, To: workerPackageID, Kind: packageRelationHosts},
			{From: managerID, To: containerID, Kind: packageRelationCreates},
			{From: containerID, To: workerID, Kind: packageRelationContains},
			{From: "package:organizer/computer", To: packetID, Kind: packageRelationObserves},
			{From: workerID, To: packetID, Kind: packageRelationUses},
			{From: managerID, To: "installation:node", Kind: packageRelationProvides},
		},
	}

	graph := kernelGraphFromInventory(inventory)
	if len(graph.Relationships) != 6 {
		t.Fatalf("expected Package/Worker/Container/Packet edges in the kernel projection, got %d", len(graph.Relationships))
	}
	if err := validateKernelComputerGraph(inventory); err != nil {
		t.Fatal(err)
	}
}

func TestKernelGraphProjectionRejectsManagerPacketObservation(t *testing.T) {
	inventory := HostRuntimeInventory{
		Packages:  []HostRuntimePackage{{ID: "package:manager/network", Roles: []PackageRole{PackageRoleManager}}},
		Packets:   []HostRuntimePacket{{ID: "packet:network:host", Kind: packetprotocol.KindNetwork, Status: "available"}},
		Relations: []HostRuntimeRelation{{From: "package:manager/network", To: "packet:network:host", Kind: packageRelationObserves}},
	}
	if err := validateKernelComputerGraph(inventory); err == nil {
		t.Fatal("expected a Manager Packet observer to be rejected")
	}
}

func TestKernelGraphProjectionRejectsWorkerWithNonWorkerPackage(t *testing.T) {
	inventory := HostRuntimeInventory{
		Packages: []HostRuntimePackage{{ID: "package:manager/container", Roles: []PackageRole{PackageRoleManager}}},
		Workers:  []HostRuntimeWorker{{ID: "worker:bad", PackageID: "package:manager/container"}},
	}
	if err := validateKernelComputerGraph(inventory); err == nil {
		t.Fatal("expected a Worker backed by a non-Worker Package to be rejected")
	}
}
