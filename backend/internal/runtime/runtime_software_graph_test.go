package runtime

import (
	"strings"
	"testing"
	"time"
)

func TestRuntimeSoftwareGraphModelsPackagesWorkersAndContainers(t *testing.T) {
	now := time.Now().UTC()
	organizer := HostRuntimePackage{ID: "package:organizer/display", Roles: []PackageRole{PackageRoleOrganizer}, ObservedAt: now}
	manager := HostRuntimePackage{ID: "package:manager/container", Roles: []PackageRole{PackageRoleManager}, ObservedAt: now}
	builder := HostRuntimePackage{ID: "package:builder/node", Roles: []PackageRole{PackageRoleBuilder}, ObservedAt: now}
	workerPackage := HostRuntimePackage{ID: "package:worker/site", Roles: []PackageRole{PackageRoleWorker}, ObservedAt: now}
	container := HostRuntimeContainer{ID: "container:site", ManagerPackageID: manager.ID, Status: "running", Ownership: "managed", ObservedAt: now}
	worker := HostRuntimeWorker{ID: "worker:site", PackageID: workerPackage.ID, ContainerID: container.ID, ManagerPackageID: manager.ID, Status: "running", Ownership: "managed", ObservedAt: now}
	inventory := HostRuntimeInventory{
		Packages:   []HostRuntimePackage{organizer, manager, builder, workerPackage},
		Containers: []HostRuntimeContainer{container}, Workers: []HostRuntimeWorker{worker},
		Relations: []HostRuntimeRelation{
			{From: organizer.ID, To: manager.ID, Kind: "coordinates", ObservedAt: now},
			{From: manager.ID, To: builder.ID, Kind: "hosts", ObservedAt: now},
			{From: builder.ID, To: workerPackage.ID, Kind: "runs", ObservedAt: now},
			{From: manager.ID, To: container.ID, Kind: "creates", ObservedAt: now},
			{From: container.ID, To: worker.ID, Kind: "contains", ObservedAt: now},
		},
	}
	if err := validateRuntimeSoftwareGraph(inventory); err != nil {
		t.Fatalf("valid Package graph rejected: %v", err)
	}
}

func TestRuntimeSoftwareGraphRejectsUnownedContainerAndNonWorkerInstance(t *testing.T) {
	now := time.Now().UTC()
	manager := HostRuntimePackage{ID: "package:manager/container", Roles: []PackageRole{PackageRoleManager}, ObservedAt: now}
	builder := HostRuntimePackage{ID: "package:builder/node", Roles: []PackageRole{PackageRoleBuilder}, ObservedAt: now}
	for _, inventory := range []HostRuntimeInventory{
		{Packages: []HostRuntimePackage{builder}, Containers: []HostRuntimeContainer{{ID: "container:bad", ManagerPackageID: manager.ID, Ownership: "observed", ObservedAt: now}}},
		{Packages: []HostRuntimePackage{manager, builder}, Workers: []HostRuntimeWorker{{ID: "worker:bad", PackageID: builder.ID, Status: "running", Ownership: "observed", ObservedAt: now}}},
	} {
		if err := validateRuntimeSoftwareGraph(inventory); err == nil {
			t.Fatal("invalid software graph was accepted")
		}
	}
}

func TestRuntimeSoftwareGraphRequiresPackageRoles(t *testing.T) {
	err := validateRuntimeSoftwareGraph(HostRuntimeInventory{Packages: []HostRuntimePackage{{ID: "package:unclassified"}}})
	if err == nil || !strings.Contains(err.Error(), "one or more roles") {
		t.Fatalf("unclassified Package error = %v", err)
	}
}

func containsRuntimeRelation(values []HostRuntimeRelation, from, to, kind string) bool {
	for _, value := range values {
		if value.From == from && value.To == to && value.Kind == kind {
			return true
		}
	}
	return false
}
