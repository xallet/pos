package kernel

import (
	"testing"

	"github.com/xallet/xallet/protocol"
)

func TestGraphValidatesPackageWorkerContainerComposition(t *testing.T) {
	graph := Graph{
		Packages: []Package{
			{ID: "package:organizer/shell", Roles: []protocol.Role{protocol.RoleOrganizer}},
			{ID: "package:manager/container", Roles: []protocol.Role{protocol.RoleManager}},
			{ID: "package:builder/node", Roles: []protocol.Role{protocol.RoleBuilder}},
			{ID: "package:worker/site", Roles: []protocol.Role{protocol.RoleWorker}},
		},
		Containers: []Container{{ID: "container:site", ManagerPackageID: "package:manager/container"}},
		Workers:    []Worker{{ID: "worker:site", PackageID: "package:worker/site", BuilderPackageID: "package:builder/node", ContainerID: "container:site"}},
		Packets:    []Packet{{ID: "packet:network:host", Kind: "network", Status: "available"}},
		Relationships: []protocol.GraphRelationship{
			{From: "package:organizer/shell", To: "package:manager/container", Kind: protocol.RelationshipHosts},
			{From: "package:manager/container", To: "package:builder/node", Kind: protocol.RelationshipHosts},
			{From: "package:builder/node", To: "package:worker/site", Kind: protocol.RelationshipHosts},
			{From: "package:manager/container", To: "container:site", Kind: protocol.RelationshipCreates},
			{From: "container:site", To: "worker:site", Kind: protocol.RelationshipContains},
			{From: "container:site", To: "packet:network:host", Kind: protocol.RelationshipUses},
			{From: "worker:site", To: "packet:network:host", Kind: protocol.RelationshipUses},
		},
	}
	if err := graph.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestGraphRejectsInvalidPackageHostChain(t *testing.T) {
	graph := Graph{
		Packages: []Package{
			{ID: "package:worker/site", Roles: []protocol.Role{protocol.RoleWorker}},
			{ID: "package:manager/container", Roles: []protocol.Role{protocol.RoleManager}},
		},
		Relationships: []protocol.GraphRelationship{{
			From: "package:worker/site", To: "package:manager/container", Kind: protocol.RelationshipHosts,
		}},
	}
	if err := graph.Validate(); err == nil {
		t.Fatal("expected a Worker-to-Manager hosts edge to be rejected")
	}
}

func TestGraphRequiresOrganizerToObservePackets(t *testing.T) {
	graph := Graph{
		Packages: []Package{{ID: "package:manager/network", Roles: []protocol.Role{protocol.RoleManager}}},
		Packets:  []Packet{{ID: "packet:network:host", Kind: "network", Status: "available"}},
		Relationships: []protocol.GraphRelationship{{
			From: "package:manager/network", To: "packet:network:host", Kind: protocol.RelationshipObserves,
		}},
	}
	if err := graph.Validate(); err == nil {
		t.Fatal("expected a Manager Packet observer to be rejected")
	}
}

func TestGraphRejectsUnownedContainer(t *testing.T) {
	graph := Graph{
		Packages:   []Package{{ID: "package:worker/site", Roles: []protocol.Role{protocol.RoleWorker}}},
		Containers: []Container{{ID: "container:site", ManagerPackageID: "package:worker/site"}},
	}
	if err := graph.Validate(); err == nil {
		t.Fatal("expected a Worker Package to be rejected as a Container manager")
	}
}

func TestGraphRejectsUnknownPackageRole(t *testing.T) {
	graph := Graph{Packages: []Package{{ID: "package:unknown", Roles: []protocol.Role{"layer"}}}}
	if err := graph.Validate(); err == nil {
		t.Fatal("expected a non-product Package role to be rejected")
	}
}
