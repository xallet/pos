package runtime

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPlanLoadPlacementDoesNotSilentlyMoveLocalPocketStorage(t *testing.T) {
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
		{NodeID: "other-computer", EntityID: "entity-1", ObservedAt: now, Engines: []EngineInventory{
			{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}},
		}},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}

	pocket, err := store.UpsertPocket(PocketInput{ID: "51515151-5151-4515-8515-515151515151", Items: []PocketItemInput{
		{ID: "data", Kind: PocketItemStorage, Class: "engine-local"},
		{ID: "api", Kind: PocketItemContainer, Source: "storage-api", DesiredStatus: string(StatusRunning), Uses: PocketItemUses{Storage: []PocketStorageAttachment{{Ref: "data", Mount: "/var/lib/api"}}}},
	}})
	if err != nil {
		t.Fatalf("create storage Pocket: %v", err)
	}
	loadID := pocket.Items[1].LoadIDs[0]
	load := Manifest{ID: loadID, ServiceID: "storage-api", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1"}}}}
	if err := control.applyLoadPlacement(LoadPlacement{
		LoadID: loadID, PocketID: pocket.PocketID, ServiceID: load.ServiceID, EntityID: "entity-1",
		TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned,
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{NodeID: identity.NodeID, EntityID: "entity-1", ObservedAt: now, Engines: []EngineInventory{
		{EngineID: EngineDocker, Available: true, Health: "degraded", Capabilities: []string{"image.oci"}},
		{EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}},
	}}); err != nil {
		t.Fatal(err)
	}
	assessment, err := control.AssessLoadFailover(loadID)
	if err != nil || assessment.Eligible || !strings.Contains(assessment.Reason, "local XSI storage data (engine-local)") {
		t.Fatalf("expected failover assessment to disclose the storage boundary: assessment=%+v err=%v", assessment, err)
	}

	_, err = control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{PreferredNodeID: "other-computer"})
	if !errors.Is(err, ErrCrossComputerStoragePlacement) || !strings.Contains(err.Error(), "data (engine-local)") || !strings.Contains(err.Error(), identity.NodeID) {
		t.Fatalf("expected Computer-local storage relocation to be rejected, got %v", err)
	}

	podman := *load.Hosts[HostDesktop].Driver
	podman.Engine.Pin = EnginePodman
	_, err = control.PlanLoadPlacement(load, &podman, LoadPlacementInput{PreferredNodeID: identity.NodeID})
	if !errors.Is(err, ErrCrossComputerStoragePlacement) || !strings.Contains(err.Error(), "OCI runtime docker") {
		t.Fatalf("expected engine-local storage runtime relocation to be rejected, got %v", err)
	}
}

func TestPlanLoadPlacementAllowsFirstPlacementOfLocalPocketStorage(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := store.UpsertNode(NodeRecordInput{NodeID: identity.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{NodeID: identity.NodeID, EntityID: "entity-1", ObservedAt: now, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}}); err != nil {
		t.Fatal(err)
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "52525252-5252-4525-8525-525252525252", Items: []PocketItemInput{
		{ID: "data", Kind: PocketItemStorage},
		{ID: "api", Kind: PocketItemContainer, Source: "storage-api", Uses: PocketItemUses{Storage: []PocketStorageAttachment{{Ref: "data", Mount: "/var/lib/api"}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	loadID := pocket.Items[1].LoadIDs[0]
	load := Manifest{ID: loadID, ServiceID: "storage-api", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1", Engine: EnginePlacement{Pin: EngineDocker}}}}}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatalf("first placement must provision storage on the selected Computer: %v", err)
	}
	if placement.TargetNodeID != identity.NodeID || placement.EngineID != EngineDocker {
		t.Fatalf("unexpected first storage placement: %+v", placement)
	}
}

func TestPlanLoadPlacementKeepsCompatibleXSIAnchorWhenAnotherComputerHasLessPressure(t *testing.T) {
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
		{NodeID: "lower-pressure-computer", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	for _, inventory := range []HostRuntimeInventory{
		{NodeID: identity.NodeID, EntityID: "entity-1", ObservedAt: now, Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}, Objects: []HostRuntimeObject{{Kind: HostRuntimeKindContainer, Source: "xallet-runtime", Ownership: "managed", CPUPercent: 80, CPUObserved: true, MemoryObserved: true}}},
		{NodeID: "lower-pressure-computer", EntityID: "entity-1", ObservedAt: now, Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}, Objects: []HostRuntimeObject{{Kind: HostRuntimeKindContainer, Source: "xallet-runtime", Ownership: "managed", CPUPercent: 1, CPUObserved: true, MemoryObserved: true}}},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "54545454-5454-4545-8545-545454545454", Items: []PocketItemInput{
		{ID: "data", Kind: PocketItemStorage},
		{ID: "api", Kind: PocketItemContainer, Source: "anchored-api", Uses: PocketItemUses{Storage: []PocketStorageAttachment{{Ref: "data", Mount: "/var/lib/api"}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	loadID := pocket.Items[1].LoadIDs[0]
	if err := control.applyLoadPlacement(LoadPlacement{LoadID: loadID, PocketID: pocket.PocketID, ServiceID: "anchored-api", EntityID: "entity-1", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	load := Manifest{ID: loadID, ServiceID: "anchored-api", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1"}}}}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatalf("a compatible XSI anchor must remain plannable: %v", err)
	}
	if placement.TargetNodeID != identity.NodeID {
		t.Fatalf("placement must retain its compatible XSI anchor, got %+v", placement)
	}
}

func TestStoragePlacementDistinguishesPortableAndProviderOwnedContracts(t *testing.T) {
	if got := storageRelocationRequirement([]storagePlacementCore{{ID: "data", Class: "transferable-local"}}); !strings.Contains(got, "snapshot hand-off") {
		t.Fatalf("transferable-local relocation requirement = %q", got)
	}
	if got := storageRelocationRequirement([]storagePlacementCore{{ID: "data", Class: "local-durable"}}); !strings.Contains(got, "not portable") {
		t.Fatalf("local-durable relocation requirement = %q", got)
	}
	local := localStoragePlacementCores([]storagePlacementCore{{ID: "external", Class: "external"}, {ID: "data", Class: "transferable-local"}})
	if len(local) != 1 || local[0].ID != "data" {
		t.Fatalf("external provider storage must not create a local placement anchor: %+v", local)
	}
}
