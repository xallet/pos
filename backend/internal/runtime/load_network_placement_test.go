package runtime

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPlanLoadPlacementDoesNotSilentlyMoveLocalPocketNetwork(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "other-computer", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	for _, inventory := range []HostRuntimeInventory{
		{NodeID: identity.NodeID, EntityID: "entity-1", ObservedAt: now, Engines: []EngineInventory{
			{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}},
			{EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}},
		}},
		{NodeID: "other-computer", EntityID: "entity-1", ObservedAt: now, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "53535353-5353-4535-8535-535353535353", Items: []PocketItemInput{
		{ID: "services", Kind: PocketItemNetwork, Scope: "engine-local"},
		{ID: "api", Kind: PocketItemContainer, Source: "network-api", DesiredStatus: string(StatusRunning), Uses: PocketItemUses{Network: "services"}},
	}})
	if err != nil {
		t.Fatalf("create network Pocket: %v", err)
	}
	loadID := pocket.Items[1].LoadIDs[0]
	load := Manifest{ID: loadID, ServiceID: "network-api", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1"}}}}
	if err := control.applyLoadPlacement(LoadPlacement{LoadID: loadID, PocketID: pocket.PocketID, ServiceID: load.ServiceID, EntityID: "entity-1", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{NodeID: identity.NodeID, EntityID: "entity-1", ObservedAt: now, Engines: []EngineInventory{
		{EngineID: EngineDocker, Available: true, Health: "degraded", Capabilities: []string{"image.oci"}},
		{EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}},
	}}); err != nil {
		t.Fatal(err)
	}
	assessment, err := control.AssessLoadFailover(loadID)
	if err != nil || assessment.Eligible || !strings.Contains(assessment.Reason, "local XNI network services (engine-local)") {
		t.Fatalf("expected failover assessment to disclose the network boundary: assessment=%+v err=%v", assessment, err)
	}

	_, err = control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{PreferredNodeID: "other-computer"})
	if !errors.Is(err, ErrCrossComputerNetworkPlacement) || !strings.Contains(err.Error(), "services (engine-local)") || !strings.Contains(err.Error(), identity.NodeID) {
		t.Fatalf("expected Computer-local network relocation to be rejected, got %v", err)
	}
	podman := *load.Hosts[HostDesktop].Driver
	podman.Engine.Pin = EnginePodman
	_, err = control.PlanLoadPlacement(load, &podman, LoadPlacementInput{PreferredNodeID: identity.NodeID})
	if !errors.Is(err, ErrCrossComputerNetworkPlacement) || !strings.Contains(err.Error(), "OCI runtime docker") {
		t.Fatalf("expected engine-local network runtime relocation to be rejected, got %v", err)
	}
}
