package runtime

import (
	"strings"
	"testing"
	"time"
)

func TestOCIPlacementItemPreservesDriverRuntimeRequirements(t *testing.T) {
	driver := &Driver{
		Kind: DriverOCI, Image: "example/worker:1", Platform: "linux/arm64",
		Engine:          EnginePlacement{Require: []string{"image.oci"}},
		Resources:       ResourceSpec{CPUs: "1", Memory: "128MiB", PIDsLimit: 128, GPUs: []string{"all"}},
		Devices:         []DeviceSpec{{Source: "/dev/fuse", Target: "/dev/fuse"}},
		Networks:        []string{"backend"},
		Volumes:         []VolumeSpec{{Source: "cache", Target: "/cache", Lifecycle: "application"}},
		ContainerHealth: &ContainerHealthSpec{Command: []string{"/healthcheck"}},
	}
	item := ociPlacementItem(driver)
	capabilities := []string{"image.oci", "resource.limits", "device.gpu", "device.mount", "network.user", "health.container", "volume.lifecycle", "platform.linux.arm64"}
	for index, requirement := range capabilities {
		available := append([]string(nil), capabilities[:index]...)
		available = append(available, capabilities[index+1:]...)
		_, _, err := selectEngine(item, map[EngineID]EngineInventory{
			EnginePodman: {EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: available},
		})
		if err == nil || !strings.Contains(err.Error(), requirement) {
			t.Fatalf("placement must require %q from the OCI driver contract, err=%v", requirement, err)
		}
	}
	engine, _, err := selectEngine(item, map[EngineID]EngineInventory{
		EnginePodman: {EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: capabilities},
	})
	if err != nil || engine.EngineID != EnginePodman {
		t.Fatalf("compatible runtime must remain selectable, engine=%+v err=%v", engine, err)
	}
}

func TestPlanLoadPlacementRejectsComputerWithoutRequiredOCIContract(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "contract-capable-computer", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: identity.NodeID, EntityID: "entity-main", ObservedAt: now,
		Engines: []EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := control.applyHostRuntimeInventory(HostRuntimeInventory{
		NodeID: "contract-capable-computer", EntityID: "entity-main", ObservedAt: now,
		Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci", "resource.limits"}}},
	}); err != nil {
		t.Fatal(err)
	}
	load := Manifest{ID: "44444444-4444-4444-8444-444444444443", ServiceID: "limited-api", Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1", Resources: ResourceSpec{Memory: "128MiB"}}},
	}}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatalf("plan placement: %v", err)
	}
	if placement.TargetNodeID != "contract-capable-computer" || placement.EngineID != EngineDocker {
		t.Fatalf("placement must avoid a runtime that cannot enforce memory limits: %+v", placement)
	}
}

func TestPlanLoadPlacementIncludesObservedExternalContainerPressure(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "external-low-pressure", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	for _, inventory := range []HostRuntimeInventory{
		{NodeID: identity.NodeID, EntityID: "entity-main", ObservedAt: now, Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}}, Containers: []HostRuntimeContainer{{ID: "container:pressure", ManagerPackageID: packageManagerPackageID("docker"), Ownership: "observed", CPUPercent: 91, MemoryBytes: 2 * 1024 * 1024 * 1024, CPUObserved: true, MemoryObserved: true}}},
		{NodeID: "external-low-pressure", EntityID: "entity-main", ObservedAt: now, Computer: Computer{OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}}, Containers: []HostRuntimeContainer{{ID: "container:pressure", ManagerPackageID: packageManagerPackageID("docker"), Ownership: "observed", CPUPercent: 2, MemoryBytes: 64 * 1024 * 1024, CPUObserved: true, MemoryObserved: true}}},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	load := Manifest{ID: "44444444-4444-4444-8444-444444444444", ServiceID: "external-pressure-api", Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1", Engine: EnginePlacement{Pin: EngineDocker}}},
	}}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatalf("plan placement: %v", err)
	}
	if placement.TargetNodeID != "external-low-pressure" {
		t.Fatalf("placement must account for external Container pressure, got %+v", placement)
	}
}

func TestPlanLoadPlacementNormalizesPressureByComputerCapacity(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "higher-capacity-computer", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	for _, inventory := range []HostRuntimeInventory{
		{NodeID: identity.NodeID, EntityID: "entity-main", ObservedAt: now, Computer: Computer{CPUCount: 2, MemoryCapacityBytes: 4 * 1024 * 1024 * 1024, OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}}, Containers: []HostRuntimeContainer{{ID: "container:pressure", ManagerPackageID: packageManagerPackageID("docker"), Ownership: "observed", CPUPercent: 100, MemoryBytes: 1 * 1024 * 1024 * 1024, CPUObserved: true, MemoryObserved: true}}},
		{NodeID: "higher-capacity-computer", EntityID: "entity-main", ObservedAt: now, Computer: Computer{CPUCount: 8, MemoryCapacityBytes: 32 * 1024 * 1024 * 1024, OCIResourceObservation: ComputerOCIResourceObservation{Complete: true, ContainerComplete: true, NetworkComplete: true, VolumeComplete: true, ObservedAt: now}}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy"}}, Containers: []HostRuntimeContainer{{ID: "container:pressure", ManagerPackageID: packageManagerPackageID("docker"), Ownership: "observed", CPUPercent: 200, MemoryBytes: 2 * 1024 * 1024 * 1024, CPUObserved: true, MemoryObserved: true}}},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	load := Manifest{ID: "44444444-4444-4444-8444-444444444445", ServiceID: "capacity-aware-api", Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1", Engine: EnginePlacement{Pin: EngineDocker}}},
	}}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatalf("plan placement: %v", err)
	}
	if placement.TargetNodeID != "higher-capacity-computer" {
		t.Fatalf("placement must compare resource pressure against Computer capacity: %+v", placement)
	}
}

func TestPlanLoadPlacementRejectsComputerWithoutRequestedResourceCapacity(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, node := range []NodeRecordInput{
		{NodeID: identity.NodeID, EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "desktop", PublicKey: identity.PublicKey, TrustLevel: NodeTrustTrusted, LastSeen: now},
		{NodeID: "sized-computer", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementRemote, Platform: "linux", TrustLevel: NodeTrustTrusted, LastSeen: now},
	} {
		if _, err := store.UpsertNode(node); err != nil {
			t.Fatal(err)
		}
	}
	for _, inventory := range []HostRuntimeInventory{
		{NodeID: identity.NodeID, EntityID: "entity-main", ObservedAt: now, Computer: Computer{CPUCount: 2, MemoryCapacityBytes: 2 * 1024 * 1024 * 1024}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci", "resource.limits"}}}},
		{NodeID: "sized-computer", EntityID: "entity-main", ObservedAt: now, Computer: Computer{CPUCount: 8, MemoryCapacityBytes: 8 * 1024 * 1024 * 1024}, Packages: []HostRuntimePackage{{ID: packageManagerPackageID("docker"), Roles: []PackageRole{PackageRoleManager}, SourceKind: "oci", ObservedAt: now}}, Engines: []EngineInventory{{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci", "resource.limits"}}}},
	} {
		if err := control.applyHostRuntimeInventory(inventory); err != nil {
			t.Fatal(err)
		}
	}
	load := Manifest{ID: "44444444-4444-4444-8444-444444444446", ServiceID: "capacity-limited-api", Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example/api:1", Resources: ResourceSpec{CPUs: "4", Memory: "4GiB"}}},
	}}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{})
	if err != nil {
		t.Fatalf("plan placement: %v", err)
	}
	if placement.TargetNodeID != "sized-computer" {
		t.Fatalf("placement must reject capacity-impossible Computer: %+v", placement)
	}
	if err := validateComputerResourceCapacity(ResourceSpec{CPUs: "3", Memory: "3GiB"}, Computer{CPUCount: 2, MemoryCapacityBytes: 2 * 1024 * 1024 * 1024}); err == nil || !strings.Contains(err.Error(), "requested CPU limit") {
		t.Fatalf("expected actionable CPU capacity error, got %v", err)
	}
	if memory, ok := parseResourceMemoryBytes("1.5GiB"); !ok || memory != 1610612736 {
		t.Fatalf("memory limit parser = %d, ok=%t", memory, ok)
	}
}

func TestComputerResourceCapacityUsesEffectiveCPUQuota(t *testing.T) {
	computer := Computer{CPUCount: 8, CPUCapacity: 1.5}
	if err := validateComputerResourceCapacity(ResourceSpec{CPUs: "2"}, computer); err == nil || !strings.Contains(err.Error(), "capacity 1.5") {
		t.Fatalf("effective CPU quota must limit resource eligibility: %v", err)
	}
	if err := validateComputerResourceCapacity(ResourceSpec{CPUs: "1.5"}, computer); err != nil {
		t.Fatalf("declared CPU at effective quota must remain eligible: %v", err)
	}
}
