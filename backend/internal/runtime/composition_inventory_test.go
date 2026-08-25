package runtime

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestExplicitCompositionAppearsInComputerPackageGraph(t *testing.T) {
	store, control := newRoutingTestStore(t)
	entity, err := control.PutEntity(EntityInput{ID: "entity-composition-inventory", DisplayName: "Composition inventory"})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: identity.NodeID, EntityID: entity.ID, NodeKind: NodeKindHost,
		PeerRole: PeerRoleMain, TrustLevel: NodeTrustTrusted, PublicKey: identity.PublicKey,
	}); err != nil {
		t.Fatal(err)
	}

	control.SetObservationPackagePolicies(RuntimeComposition{Configured: true, ID: "desktop"}, []PluginManifest{{
		ID: "xallet.io/example-worker", Name: "Example Worker", Version: "1.2.3",
		Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleWorker},
		Capabilities: []string{"apply"}, Provides: []string{"worker.example"},
	}})

	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatal(err)
	}
	var found *HostRuntimePackage
	for index := range inventory.Packages {
		if inventory.Packages[index].ID == "xallet.io/example-worker" {
			found = &inventory.Packages[index]
			break
		}
	}
	if found == nil {
		t.Fatalf("active composition Package was not projected into Computer inventory: %#v", inventory.Packages)
	}
	if found.SourceKind != "composition" || found.Version != "1.2.3" || found.Status != "active" ||
		!packageHasRole(*found, PackageRoleWorker) || found.ObservedByPackageID != found.ID ||
		!containsStringValue(found.Capabilities, "apply") || !containsStringValue(found.Capabilities, "worker.apply") ||
		!containsStringValue(found.Capabilities, "worker.example") {
		t.Fatalf("unexpected active composition Package projection: %#v", *found)
	}
}
