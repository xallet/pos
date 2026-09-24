package runtime

import (
	"strings"
	"testing"
	"time"

	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
)

func TestRuntimeComputerGraphModelsPackagesPacksAndPackets(t *testing.T) {
	now := time.Now().UTC()
	organizer := HostRuntimePackage{ID: "package:organizer/display", Roles: []PackageRole{PackageRoleOrganizer}, ObservedAt: now}
	manager := HostRuntimePackage{ID: "package:manager/container", Roles: []PackageRole{PackageRoleManager}, ObservedAt: now}
	builder := HostRuntimePackage{ID: "package:builder/node", Roles: []PackageRole{PackageRoleBuilder}, ObservedAt: now}
	workerPackage := HostRuntimePackage{ID: "package:worker/site", Roles: []PackageRole{PackageRoleWorker}, ObservedAt: now}
	container := HostRuntimeContainer{ID: "container:site", ManagerPackageID: manager.ID, Status: "running", Ownership: "managed", ObservedAt: now}
	worker := HostRuntimeWorker{ID: "worker:site", PackageID: workerPackage.ID, ContainerID: container.ID, ManagerPackageID: manager.ID, Status: "running", Ownership: "managed", ObservedAt: now}
	packet := HostRuntimePacket{ID: "packet:network:computer", Kind: packetprotocol.KindNetwork, Status: "available", ObservedAt: now}
	installation := HostRuntimeInstallation{ID: "installation:node", PackageID: manager.ID, Name: "Node.js", Status: "installed", ObservedAt: now}
	inventory := HostRuntimeInventory{
		Packages:   []HostRuntimePackage{organizer, manager, builder, workerPackage},
		Containers: []HostRuntimeContainer{container}, Workers: []HostRuntimeWorker{worker},
		Packets:       []HostRuntimePacket{packet},
		Installations: []HostRuntimeInstallation{installation},
		Relations: []HostRuntimeRelation{
			{From: organizer.ID, To: manager.ID, Kind: "hosts", ObservedAt: now},
			{From: manager.ID, To: builder.ID, Kind: "hosts", ObservedAt: now},
			{From: builder.ID, To: workerPackage.ID, Kind: "hosts", ObservedAt: now},
			{From: manager.ID, To: builder.ID, Kind: "requires", ObservedAt: now},
			{From: organizer.ID, To: workerPackage.ID, Kind: "observes", ObservedAt: now},
			{From: manager.ID, To: installation.ID, Kind: "provides", ObservedAt: now},
			{From: manager.ID, To: container.ID, Kind: "creates", ObservedAt: now},
			{From: container.ID, To: worker.ID, Kind: "contains", ObservedAt: now},
			{From: organizer.ID, To: packet.ID, Kind: "observes", ObservedAt: now},
			{From: container.ID, To: packet.ID, Kind: "uses", ObservedAt: now},
			{From: worker.ID, To: packet.ID, Kind: "uses", ObservedAt: now},
		},
	}
	if err := validateRuntimeComputerGraph(inventory); err != nil {
		t.Fatalf("valid Package graph rejected: %v", err)
	}
}

func TestRuntimeComputerGraphRejectsUnownedContainerAndNonWorkerInstance(t *testing.T) {
	now := time.Now().UTC()
	manager := HostRuntimePackage{ID: "package:manager/container", Roles: []PackageRole{PackageRoleManager}, ObservedAt: now}
	builder := HostRuntimePackage{ID: "package:builder/node", Roles: []PackageRole{PackageRoleBuilder}, ObservedAt: now}
	for _, inventory := range []HostRuntimeInventory{
		{Packages: []HostRuntimePackage{builder}, Containers: []HostRuntimeContainer{{ID: "container:bad", ManagerPackageID: manager.ID, Ownership: "observed", ObservedAt: now}}},
		{Packages: []HostRuntimePackage{manager, builder}, Workers: []HostRuntimeWorker{{ID: "worker:bad", PackageID: builder.ID, Status: "running", Ownership: "observed", ObservedAt: now}}},
	} {
		if err := validateRuntimeComputerGraph(inventory); err == nil {
			t.Fatal("invalid software graph was accepted")
		}
	}
}

func TestRuntimeComputerGraphRequiresPackageRoles(t *testing.T) {
	err := validateRuntimeComputerGraph(HostRuntimeInventory{Packages: []HostRuntimePackage{{ID: "package:unclassified"}}})
	if err == nil || !strings.Contains(err.Error(), "one or more roles") {
		t.Fatalf("unclassified Package error = %v", err)
	}
}

func TestRuntimeObservationProvenanceDefaultsWithoutLeakingHostDetails(t *testing.T) {
	now := time.Now().UTC()
	managerID := "package:manager/installer"
	inventory := HostRuntimeInventory{
		Packages:      []HostRuntimePackage{{ID: managerID, Roles: []PackageRole{PackageRoleManager}, ObservedAt: now}},
		Workers:       []HostRuntimeWorker{{ID: "worker:one", PackageID: managerID, ManagerPackageID: managerID, ObservedAt: now}},
		Containers:    []HostRuntimeContainer{{ID: "container:one", ManagerPackageID: managerID, Ownership: "observed", ObservedAt: now}},
		Installations: []HostRuntimeInstallation{{ID: "installation:one", PackageID: managerID, Name: "tool", Status: "installed", ObservedAt: now}},
		Relations:     []HostRuntimeRelation{{From: managerID, To: "installation:one", Kind: packageRelationProvides, ObservedAt: now}},
	}
	normalizeRuntimeObservationProvenance(&inventory)
	if inventory.Packages[0].ObservedByPackageID != localRuntimePackageID ||
		inventory.Workers[0].ObservedByPackageID != managerID ||
		inventory.Containers[0].ObservedByPackageID != managerID ||
		inventory.Installations[0].ObservedByPackageID != managerID ||
		inventory.Relations[0].ObservedByPackageID != managerID {
		t.Fatalf("observations were not tied to source Packages: %+v", inventory)
	}
	for _, value := range []time.Time{
		inventory.Packages[0].ObservedAt, inventory.Workers[0].ObservedAt,
		inventory.Containers[0].ObservedAt, inventory.Installations[0].ObservedAt,
		inventory.Relations[0].ObservedAt,
	} {
		if value.IsZero() {
			t.Fatal("observation timestamp was lost")
		}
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
