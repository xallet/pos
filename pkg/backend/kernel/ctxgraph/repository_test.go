package ctxgraph

import (
	"context"
	"errors"
	"reflect"
	"testing"

	ctxgraph "github.com/webong/ctx/graph"
	packagekernel "github.com/xallet/xallet/kernel"
	packageprotocol "github.com/xallet/xallet/protocol"
	packetprotocol "github.com/xallet/xallet/protocol/packet"
)

func TestRepositoryRoundTripsSeparateComputerGraphs(t *testing.T) {
	store := ctxgraph.NewMemory()
	repository, err := New(store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })

	desired := testComputerGraph()
	commit, err := repository.Replace(context.Background(), "computer:main", desired, ReplaceOptions{IdempotencyKey: "observation:1"})
	if err != nil {
		t.Fatal(err)
	}
	if commit.Revision != 1 {
		t.Fatalf("expected first CTX revision 1, got %d", commit.Revision)
	}
	matches, err := repository.Matches(context.Background(), "computer:main", desired)
	if err != nil {
		t.Fatal(err)
	}
	if !matches {
		t.Fatal("expected CTX to match the accepted semantic graph")
	}
	if _, err := repository.Replace(context.Background(), "computer:guest", packagekernel.Graph{}, ReplaceOptions{}); err != nil {
		t.Fatal(err)
	}

	observed, found, err := repository.Computer(context.Background(), "computer:main")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("expected main Computer graph marker")
	}
	sortGraph(&desired)
	if !reflect.DeepEqual(observed, desired) {
		t.Fatalf("CTX graph round trip mismatch\nobserved: %#v\ndesired: %#v", observed, desired)
	}
	guest, found, err := repository.Computer(context.Background(), "computer:guest")
	if err != nil {
		t.Fatal(err)
	}
	if !found || len(guest.Packages)+len(guest.Workers)+len(guest.Containers)+len(guest.Packets)+len(guest.Relationships) != 0 {
		t.Fatalf("expected a distinct empty guest Computer graph, got %#v", guest)
	}
}

func TestRepositoryReplacementRemovesStaleComputerFacts(t *testing.T) {
	repository, err := New(ctxgraph.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	if _, err := repository.Replace(context.Background(), "computer:main", testComputerGraph(), ReplaceOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.Replace(context.Background(), "computer:main", packagekernel.Graph{}, ReplaceOptions{}); err != nil {
		t.Fatal(err)
	}
	observed, found, err := repository.Computer(context.Background(), "computer:main")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("replacement removed the Computer marker")
	}
	if len(observed.Packages)+len(observed.Workers)+len(observed.Containers)+len(observed.Packets)+len(observed.Relationships) != 0 {
		t.Fatalf("stale graph records survived replacement: %#v", observed)
	}
}

func TestRepositoryUsesCTXConflictAndIdempotencySemantics(t *testing.T) {
	repository, err := New(ctxgraph.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	desired := testComputerGraph()
	first, err := repository.Replace(context.Background(), "computer:main", desired, ReplaceOptions{IdempotencyKey: "observation:1"})
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := repository.Replace(context.Background(), "computer:main", desired, ReplaceOptions{IdempotencyKey: "observation:1"})
	if err != nil {
		t.Fatal(err)
	}
	if !replayed.Replayed || replayed.Revision != first.Revision {
		t.Fatalf("expected CTX idempotent replay of revision %d, got %#v", first.Revision, replayed)
	}
	stale := uint64(0)
	if _, err := repository.Replace(context.Background(), "computer:main", desired, ReplaceOptions{ExpectedRevision: &stale}); !errors.Is(err, ctxgraph.ErrConflict) {
		t.Fatalf("expected CTX revision conflict, got %v", err)
	}
}

func TestRepositorySchemaRejectsNonXalletKinds(t *testing.T) {
	store := ctxgraph.NewMemory()
	repository, err := New(store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repository.Close() })
	_, err = store.Apply(context.Background(), ctxgraph.Transaction{
		Namespace: Namespace,
		Vertices: []ctxgraph.Vertex{{
			ID:         computerPrefix("computer:main") + "foreign",
			Kind:       Namespace + "/foreign",
			Attributes: map[string]any{"computerId": "computer:main"},
		}},
	})
	if err == nil {
		t.Fatal("expected Xallet schema validation to reject an unknown CTX vertex kind")
	}
}

func testComputerGraph() packagekernel.Graph {
	return packagekernel.Graph{
		Packages: []packagekernel.Package{
			{ID: "package:organizer/computer", Name: "Computer", Roles: []packageprotocol.Role{packageprotocol.RoleOrganizer}},
			{ID: "package:manager/container", Name: "Container Manager", Roles: []packageprotocol.Role{packageprotocol.RoleManager}},
			{ID: "package:builder/node", Name: "Node.js", Roles: []packageprotocol.Role{packageprotocol.RoleBuilder}},
			{ID: "package:worker/site", Name: "Site", Roles: []packageprotocol.Role{packageprotocol.RoleWorker}},
		},
		Workers: []packagekernel.Worker{{
			ID: "worker:site", PackageID: "package:worker/site", BuilderPackageID: "package:builder/node",
			ContainerID: "container:site", ManagerPackageID: "package:manager/container", Status: "running", Ownership: "managed",
		}},
		Containers: []packagekernel.Container{{
			ID: "container:site", ManagerPackageID: "package:manager/container", Status: "running", Ownership: "managed",
		}},
		Packets: []packagekernel.Packet{{ID: "packet:network:host", Kind: packetprotocol.KindNetwork, Status: "available"}},
		Relationships: []packageprotocol.GraphRelationship{
			{From: "package:organizer/computer", To: "package:manager/container", Kind: packageprotocol.RelationshipHosts},
			{From: "package:manager/container", To: "package:builder/node", Kind: packageprotocol.RelationshipHosts},
			{From: "package:builder/node", To: "package:worker/site", Kind: packageprotocol.RelationshipHosts},
			{From: "package:manager/container", To: "container:site", Kind: packageprotocol.RelationshipCreates},
			{From: "container:site", To: "worker:site", Kind: packageprotocol.RelationshipContains},
			{From: "package:organizer/computer", To: "packet:network:host", Kind: packageprotocol.RelationshipObserves},
			{From: "worker:site", To: "packet:network:host", Kind: packageprotocol.RelationshipUses},
		},
	}
}
