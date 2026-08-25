package runtime

import (
	"testing"
	"time"
)

func TestKernelGraphProjectionValidatesPackageWorkerContainerComposition(t *testing.T) {
	now := time.Now().UTC()
	managerID := "package:manager/container"
	builderID := "package:builder/node"
	workerPackageID := "package:worker/site"
	containerID := "container:site"
	workerID := "worker:site"
	inventory := HostRuntimeInventory{
		Packages: []HostRuntimePackage{
			{ID: managerID, Roles: []PackageRole{PackageRoleManager}, ObservedAt: now},
			{ID: builderID, Roles: []PackageRole{PackageRoleBuilder}, ObservedAt: now},
			{ID: workerPackageID, Roles: []PackageRole{PackageRoleWorker}, ObservedAt: now},
		},
		Containers: []HostRuntimeContainer{{ID: containerID, ManagerPackageID: managerID, Ownership: "managed", ObservedAt: now}},
		Workers:    []HostRuntimeWorker{{ID: workerID, PackageID: workerPackageID, ContainerID: containerID, ObservedAt: now}},
		Relations: []HostRuntimeRelation{
			{From: managerID, To: builderID, Kind: packageRelationHosts},
			{From: builderID, To: workerPackageID, Kind: packageRelationHosts},
			{From: managerID, To: containerID, Kind: packageRelationCreates},
			{From: containerID, To: workerID, Kind: packageRelationContains},
			{From: managerID, To: "installation:node", Kind: packageRelationProvides},
		},
	}

	graph := kernelGraphFromInventory(inventory)
	if len(graph.Relationships) != 4 {
		t.Fatalf("expected only Package/Worker/Container edges in the kernel projection, got %d", len(graph.Relationships))
	}
	if err := validateKernelSoftwareGraph(inventory); err != nil {
		t.Fatal(err)
	}
}

func TestKernelGraphProjectionRejectsWorkerWithNonWorkerPackage(t *testing.T) {
	inventory := HostRuntimeInventory{
		Packages: []HostRuntimePackage{{ID: "package:manager/container", Roles: []PackageRole{PackageRoleManager}}},
		Workers:  []HostRuntimeWorker{{ID: "worker:bad", PackageID: "package:manager/container"}},
	}
	if err := validateKernelSoftwareGraph(inventory); err == nil {
		t.Fatal("expected a Worker backed by a non-Worker Package to be rejected")
	}
}
