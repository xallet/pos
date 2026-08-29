package runtime

import (
	"testing"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

func TestAssessLoadPlacementExplainsComputerEligibility(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Entity"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	control.now = func() time.Time { return now }
	for _, input := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "stale-computer", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "untrusted-computer", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustUntrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(input); err != nil {
			t.Fatal(err)
		}
	}
	for _, inventory := range []HostRuntimeInventory{
		{NodeID: identity.NodeID, EntityID: "entity-1", ObservedAt: now, Computer: Computer{CPUCount: 8, MemoryCapacityBytes: 8 * 1024 * 1024 * 1024, OCIResourceObservation: ComputerOCIResourceObservation{ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci"}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci", "resource.limits"}}}, Containers: []HostRuntimeContainer{{ID: "container:managed", ManagerPackageID: packageManagerPackageID("docker"), Ownership: "managed", Status: "running", CPUPercent: 35, MemoryBytes: 2 * 1024 * 1024 * 1024, CPUObserved: true, MemoryObserved: true}}},
		{NodeID: "stale-computer", EntityID: "entity-1", ObservedAt: now.Add(-3 * time.Minute), Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}},
		{NodeID: "untrusted-computer", EntityID: "entity-1", ObservedAt: now, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	load := Manifest{ID: "56565656-5656-4565-8565-565656565656", ServiceID: "assessment-api", Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1", Resources: ResourceSpec{CPUs: "2", Memory: "1GiB"}}}}}
	assessment, err := control.AssessLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatal(err)
	}
	if assessment.Selected == nil || assessment.Selected.ComputerNodeID != identity.NodeID || assessment.Selected.EngineID != EngineDocker {
		t.Fatalf("expected local healthy Computer to be selected: %+v", assessment)
	}
	capacity := assessment.Selected.Capacity
	if capacity == nil || capacity.RequestedCPU != 2 || capacity.RequestedMemoryBytes != 1024*1024*1024 || capacity.CPUCapacity != 8 || capacity.MemoryCapacityBytes != 8*1024*1024*1024 || capacity.ManagedCPUPercent != 35 || capacity.ManagedMemoryBytes != 2*1024*1024*1024 || !capacity.PressureKnown {
		t.Fatalf("expected privacy-safe capacity explanation: %+v", capacity)
	}
	if assessment.Resolution.Status != packagekernel.ResolutionResolved || assessment.Resolution.SelectedNodeID != identity.NodeID || assessment.Resolution.SelectedPackageID != ociPackageID(EngineDocker) {
		t.Fatalf("placement must be resolved through the kernel Package/Node resolver: %+v", assessment.Resolution)
	}
	reasons := map[string]string{}
	for _, candidate := range assessment.Candidates {
		reasons[candidate.ComputerNodeID] = candidate.Reason
	}
	if reasons["stale-computer"] != "runtime inventory is stale" || reasons["untrusted-computer"] != "host Computer is not paired or trusted" {
		t.Fatalf("assessment must expose blocking reasons: %+v", assessment.Candidates)
	}
	if assessment.BlockedReason != "" {
		t.Fatalf("eligible assessment must not report a blocked reason: %+v", assessment)
	}

	blocked, err := control.AssessLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{PreferredNodeID: "stale-computer"})
	if err != nil || blocked.Selected != nil || blocked.BlockedReason == "" {
		t.Fatalf("preferred stale Computer must be explained as blocked: value=%+v err=%v", blocked, err)
	}
}
