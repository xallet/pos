package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPlanLoadPlacementAllowsVerifiedTransferableStorageMove(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-move", DisplayName: "Move"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-move", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "move-target", EntityID: "entity-move", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", PublicKey: newTestNodeKey(t).publicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	for _, nodeID := range []string{identity.NodeID, "move-target"} {
		if err := control.applyHostRuntimeInventory(HostRuntimeInventory{NodeID: nodeID, EntityID: "entity-move", ObservedAt: now, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}}); err != nil {
			t.Fatal(err)
		}
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "56565656-5656-4565-8565-565656565656", Items: []PocketItemInput{
		{ID: "data", Kind: PocketItemStorage, Class: "transferable-local", Driver: "xallet-local", Scope: "host"},
		{ID: "api", Kind: PocketItemContainer, Source: "move-api", DesiredStatus: string(StatusStopped), Uses: PocketItemUses{Storage: []PocketStorageAttachment{{Ref: "data", Mount: "/var/lib/api"}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	loadID := pocket.Items[1].LoadIDs[0]
	load := Manifest{ID: loadID, ServiceID: "move-api", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1", Engine: EnginePlacement{Pin: EngineDocker}}}}}
	if err := control.applyLoadPlacement(LoadPlacement{LoadID: loadID, PocketID: pocket.PocketID, ServiceID: load.ServiceID, EntityID: "entity-move", TargetNodeID: identity.NodeID, EngineID: EngineDocker, Revision: 1, Status: LoadPlacementPlanned, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	store.SetDesiredStatus(loadID, StatusStopped)
	store.SetStatus(loadID, StatusStopped, "stopped for storage move")
	volume := PocketVolumeRecord{ID: "90909090-9090-4909-8909-909090909090", ApplicationID: pocket.PocketID, ManifestID: "data", Driver: "xallet-local", Scope: "host", Transfer: "snapshot", Status: PocketVolumeReady, Attachments: []PocketVolumeAttachment{}, CreatedAt: now, UpdatedAt: now}
	store.mu.Lock()
	store.pocketRuntimes[pocket.PocketID] = PocketRuntimeRecord{ID: pocket.PocketID, Status: PocketStopped, Desired: PocketStopped, Loads: []Load{}, Volumes: []PocketVolumeRecord{volume}, CreatedAt: now, UpdatedAt: now}
	store.mu.Unlock()
	record, err := store.GetPocketRuntime(pocket.PocketID)
	if err != nil {
		t.Fatal(err)
	}
	volume = record.Volumes[0]
	handoffID := "67676767-6767-4676-8676-676767676767"
	targetVolumeID := "78787878-7878-4787-8787-787878787878"
	snapshot := PocketVolumeSnapshot{ID: "89898989-8989-4898-8898-898989898989", VolumeID: volume.ID, ManifestID: volume.ManifestID, SizeBytes: 1, SHA256: strings.Repeat("a", 64), CreatedAt: now}
	snapshot.Handoffs = []PocketVolumeSnapshotHandoff{{ID: handoffID, SnapshotID: snapshot.ID, SourceComputerNodeID: identity.NodeID, TargetComputerNodeID: "move-target", Status: PocketVolumeSnapshotHandoffRestored, ExpiresAt: now.Add(time.Hour), Attestations: []PocketVolumeSnapshotHandoffAttestation{{Stage: PocketVolumeSnapshotHandoffRestored, ComputerNodeID: "move-target", TargetVolumeID: targetVolumeID, OccurredAt: now, Signature: "signed"}}, CreatedAt: now, UpdatedAt: now}}
	volume.Snapshots = []PocketVolumeSnapshot{snapshot}
	if _, err := store.SetPocketVolumes(record.ID, []PocketVolumeRecord{volume}); err != nil {
		t.Fatal(err)
	}
	if _, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{PreferredNodeID: "move-target", StorageHandoffID: handoffID, TargetVolumeID: "wrong-volume"}); !errors.Is(err, ErrCrossComputerStoragePlacement) {
		t.Fatalf("wrong target volume must reject the move, got %v", err)
	}
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, supervisor)
	body, _ := json.Marshal(LoadPlacementMoveInput{TargetNodeID: "move-target", TargetVolumeID: targetVolumeID, StorageHandoffID: handoffID})
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/loads/"+load.ID+"/placement/move", strings.NewReader(string(body))))
	if response.Code != http.StatusOK {
		t.Fatalf("storage move API status %d: %s", response.Code, response.Body.String())
	}
	var result LoadPlacementMoveResult
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	placement := result.Placement
	if result.StorageHandoffID != handoffID || result.TargetVolumeID != targetVolumeID {
		t.Fatalf("storage move API omitted proof metadata: %+v", result)
	}
	if placement.TargetNodeID != "move-target" || placement.Revision != 2 {
		t.Fatalf("unexpected moved placement: %+v", placement)
	}
}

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
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{NodeID: identity.NodeID, EntityID: "entity-1", ObservedAt: now, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}}); err != nil {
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
		{NodeID: identity.NodeID, EntityID: "entity-1", ObservedAt: now, Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}, Containers: []HostRuntimeContainer{{ID: "container:pressure", ManagerPackageID: packageManagerPackageID("docker"), Ownership: "managed", CPUPercent: 80, CPUObserved: true, MemoryObserved: true}}},
		{NodeID: "lower-pressure-computer", EntityID: "entity-1", ObservedAt: now, Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}, Containers: []HostRuntimeContainer{{ID: "container:pressure", ManagerPackageID: packageManagerPackageID("docker"), Ownership: "managed", CPUPercent: 1, CPUObserved: true, MemoryObserved: true}}},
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
