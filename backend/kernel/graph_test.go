package kernel

import (
	"testing"

	"github.com/akive/xallet/backend/protocol"
)

func TestGraphValidatesPackageWorkerContainerComposition(t *testing.T) {
	graph := Graph{
		Packages: []Package{
			{ID: "package:manager/container", Roles: []protocol.Role{protocol.RoleManager}},
			{ID: "package:builder/node", Roles: []protocol.Role{protocol.RoleBuilder}},
			{ID: "package:worker/site", Roles: []protocol.Role{protocol.RoleWorker}},
		},
		Containers: []Container{{ID: "container:site", ManagerPackageID: "package:manager/container"}},
		Workers:    []Worker{{ID: "worker:site", PackageID: "package:worker/site", BuilderPackageID: "package:builder/node", ContainerID: "container:site"}},
		Relationships: []protocol.GraphRelationship{
			{From: "package:manager/container", To: "package:builder/node", Kind: protocol.RelationshipHosts},
			{From: "package:builder/node", To: "package:worker/site", Kind: protocol.RelationshipHosts},
			{From: "package:manager/container", To: "container:site", Kind: protocol.RelationshipCreates},
			{From: "container:site", To: "worker:site", Kind: protocol.RelationshipContains},
		},
	}
	if err := graph.Validate(); err != nil {
		t.Fatal(err)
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
