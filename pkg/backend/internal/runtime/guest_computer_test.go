package runtime

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGuestComputerBindsTrustedHostAndResolvesGuestOCI(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	local, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish local Computer: %v", err)
	}
	now := time.Now().UTC()
	local.Packages = append(local.Packages, HostRuntimePackage{
		Schema: "xallet.runtime.package.v1", ID: virtualizerPackageID(string(HypervisorQEMU)), Name: "QEMU Virtualization",
		Roles: []PackageRole{PackageRoleOrganizer}, SourceKind: "virtualization", Capabilities: []string{"computer.guest.lifecycle", "virtualization.linux", "virtualization.qemu"}, Status: "available", ObservedAt: now,
	})
	if err := control.applyHostRuntimeInventory(local); err != nil {
		t.Fatalf("apply virtualizer Computer graph: %v", err)
	}
	virtualizer, err := control.ResolveLocalVirtualizerRuntime(HypervisorQEMU)
	if err != nil || virtualizer.OrganizerPackageID != virtualizerPackageID(string(HypervisorQEMU)) {
		t.Fatalf("resolve virtualizer foundation: %+v, %v", virtualizer, err)
	}
	guest, err := control.ObserveLocalGuestComputer("vm-load-1", virtualizer.OrganizerPackageID, HypervisorQEMU, StatusRunning)
	if err != nil || guest.ID != guestComputerID("vm-load-1") || guest.HostNodeID != "" {
		t.Fatalf("observe guest Computer: %+v, %v", guest, err)
	}

	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: "guest-host-1", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice,
		Platform: "linux", TrustLevel: NodeTrustTrusted,
	}); err != nil {
		t.Fatalf("register trusted guest host: %v", err)
	}
	guestInventory := HostRuntimeInventory{
		Schema: "xallet.runtime.inventory.v1", NodeID: "guest-host-1", EntityID: "entity-main", Computer: Computer{Schema: computerSchema},
		Engines: []EngineInventory{{EngineID: EnginePodman, Available: true, Health: "healthy", Version: "5.4.0", ObservedAt: now}},
		Packages: []HostRuntimePackage{{
			Schema: "xallet.runtime.package.v1", ID: ociPackageID(EnginePodman), Name: "Podman", Roles: []PackageRole{PackageRoleManager}, SourceKind: "engine",
			RuntimeID: EnginePodman, Capabilities: []string{"oci.containers", "runtime.oci.podman"}, Status: "available", ObservedAt: now,
		}},
		ObservedAt: now,
	}
	if err := control.applyHostRuntimeInventory(guestInventory); err != nil {
		t.Fatalf("publish guest Computer inventory: %v", err)
	}
	guest, err = control.BindLocalGuestComputer(guest.ID, "guest-host-1")
	if err != nil || guest.HostNodeID != "guest-host-1" {
		t.Fatalf("bind guest host: %+v, %v", guest, err)
	}
	resolved, err := control.ResolveGuestOCIContainerRuntime(guest.ID, EnginePodman)
	if err != nil || resolved.Status != "ready" || resolved.GuestComputerID != guest.ID || resolved.ComputerNodeID != "guest-host-1" || resolved.PackageID != ociPackageID(EnginePodman) || resolved.EngineID != EnginePodman {
		t.Fatalf("resolve guest OCI foundation: %+v, %v", resolved, err)
	}
	load := Manifest{
		ID:        "f8d3553e-7d02-4a03-a4d8-df6d63d83c50",
		ServiceID: "guest-api",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverOCI, Image: "example/guest-api:1", Engine: EnginePlacement{Pin: EnginePodman},
		}}},
	}
	placement, err := control.PlanLoadPlacement(load, load.Hosts[HostDesktop].Driver, LoadPlacementInput{GuestComputerID: guest.ID})
	if err != nil {
		t.Fatalf("plan guest Computer load placement: %v", err)
	}
	if placement.TargetNodeID != "guest-host-1" || placement.GuestComputerID != guest.ID || placement.EngineID != EnginePodman {
		t.Fatalf("expected placement pinned to guest host and OCI runtime, got %+v", placement)
	}
	audit, auditErr := control.ListAudit()
	if auditErr != nil || !containsAuditResolution(audit, load.ID, "guest-host-1", ociPackageID(EnginePodman)) {
		t.Fatalf("guest placement must retain kernel container.create resolution audit: %+v, %v", audit, auditErr)
	}
	savedPlacement, err := control.GetLoadPlacement(load.ID)
	if err != nil || savedPlacement.GuestComputerID != guest.ID || savedPlacement.TargetNodeID != "guest-host-1" {
		t.Fatalf("persist guest Computer placement: %+v, %v", savedPlacement, err)
	}
	if err := control.ValidateGuestLoadPlacement(placement); err != nil {
		t.Fatalf("validate parent-owned guest placement: %v", err)
	}

	parent, err := control.GetHostRuntimeInventory(local.NodeID)
	if err != nil || !containsRuntimeRelation(parent.Computer.Relations, virtualizer.OrganizerPackageID, guest.ID, "creates") ||
		!containsRuntimeRelation(parent.Computer.Relations, virtualizer.OrganizerPackageID, guest.ID, "uses") {
		t.Fatalf("expected virtualizer-to-guest relationship: %+v, %v", parent.Computer.Relations, err)
	}
	if _, err := control.ObserveLocalGuestComputer("vm-load-1", virtualizer.OrganizerPackageID, HypervisorQEMU, StatusStopped); err != nil {
		t.Fatalf("mark guest stopped: %v", err)
	}
	if err := control.ValidateGuestLoadPlacement(placement); err == nil {
		t.Fatal("expected parent-owned guest placement to block after guest stop")
	}
}

func containsAuditResolution(entries []AuditEntry, resourceID, nodeID, packageID string) bool {
	for _, entry := range entries {
		if entry.Kind != "LOAD_PLACEMENT_RESOLVED" || entry.ResourceID != resourceID {
			continue
		}
		resolution, ok := entry.Details["resolution"].(map[string]any)
		if ok && resolution["selectedNodeId"] == nodeID && resolution["selectedPackageId"] == packageID && resolution["status"] == "resolved" {
			return true
		}
	}
	return false
}

func TestGuestComputerRejectsDegradedOCIRuntime(t *testing.T) {
	now := time.Now().UTC()
	inventory := HostRuntimeInventory{
		Schema: "xallet.runtime.inventory.v1", NodeID: "guest-host-1", EntityID: "entity-main", Computer: Computer{Schema: computerSchema},
		Engines: []EngineInventory{{EngineID: EnginePodman, Available: true, Health: "degraded", ObservedAt: now}},
		Packages: []HostRuntimePackage{{
			Schema: "xallet.runtime.package.v1", ID: ociPackageID(EnginePodman), Roles: []PackageRole{PackageRoleManager}, SourceKind: "engine", RuntimeID: EnginePodman,
			Capabilities: []string{"oci.containers"}, Status: "available", ObservedAt: now,
		}},
		ObservedAt: now,
	}
	if _, err := resolveOCIContainerRuntime(inventory, EnginePodman); err == nil {
		t.Fatal("expected degraded guest OCI runtime to be rejected")
	}
}

func TestResolveLocalVirtualizerRuntimeRejectsStaleComputerInventory(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	managerID := virtualizerPackageID(string(HypervisorQEMU))
	inventory.Packages = append(inventory.Packages, HostRuntimePackage{ID: managerID, Roles: []PackageRole{PackageRoleOrganizer}, SourceKind: "virtualization", Capabilities: []string{"computer.guest.lifecycle", "virtualization.qemu"}, Status: "available", ObservedAt: now})
	inventory.ObservedAt = now.Add(-runtimeInventoryFreshness - time.Second)
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	if _, err := control.ResolveLocalVirtualizerRuntime(HypervisorQEMU); err == nil || !strings.Contains(err.Error(), "Computer inventory is stale") {
		t.Fatalf("stale Computer inventory must not resolve virtualizer runtime: %v", err)
	}
}

func TestGuestLifecycleDoesNotRefreshParentComputerInventory(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	managerID := virtualizerPackageID(string(HypervisorQEMU))
	inventory.Packages = append(inventory.Packages, HostRuntimePackage{ID: managerID, Roles: []PackageRole{PackageRoleOrganizer}, SourceKind: "virtualization", Capabilities: []string{"computer.guest.lifecycle"}, Status: "available", ObservedAt: now})
	inventory.ObservedAt = now.Add(-runtimeInventoryFreshness - time.Second)
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}
	if _, err := control.ObserveLocalGuestComputer("vm-load-1", managerID, HypervisorQEMU, StatusRunning); err != nil {
		t.Fatalf("observe guest: %v", err)
	}
	if _, err := control.ObserveLocalGuestComputer("vm-load-1", managerID, HypervisorQEMU, StatusStopped); err != nil {
		t.Fatalf("update guest: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: "guest-host-1", EntityID: "entity-main", NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
		Placement: NodePlacementDevice, TrustLevel: NodeTrustTrusted,
	}); err != nil {
		t.Fatalf("register guest host: %v", err)
	}
	if _, err := control.BindLocalGuestComputer(guestComputerID("vm-load-1"), "guest-host-1"); err != nil {
		t.Fatalf("bind guest: %v", err)
	}
	observed, err := control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if observed.Computer.Health.InventoryFresh || observed.Computer.Health.Status != "stale" {
		t.Fatalf("guest lifecycle must not refresh parent Computer inventory: %+v", observed.Computer.Health)
	}
	if len(observed.Computer.GuestComputers) != 1 || observed.Computer.GuestComputers[0].Status != string(StatusStopped) || observed.Computer.GuestComputers[0].HostNodeID != "guest-host-1" {
		t.Fatalf("expected current guest attachment without changing parent freshness: %+v", observed.Computer.GuestComputers)
	}
}

func TestSupervisorObservesVirtualMachineAsGuestComputer(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorQEMU)
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{load}), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish local Computer: %v", err)
	}
	now := time.Now().UTC()
	inventory.Packages = append(inventory.Packages, HostRuntimePackage{
		Schema: "xallet.runtime.package.v1", ID: virtualizerPackageID(string(HypervisorQEMU)), Name: "QEMU Virtualization",
		Roles: []PackageRole{PackageRoleOrganizer}, SourceKind: "virtualization", Capabilities: []string{"computer.guest.lifecycle", "virtualization.linux", "virtualization.qemu"}, Status: "available", ObservedAt: now,
	})
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("apply virtualizer inventory: %v", err)
	}
	manager := newFakeVirtualMachineManager(HypervisorQEMU)
	supervisor := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetVirtualMachineManagers(map[VMHypervisor]VirtualMachineManager{HypervisorQEMU: manager})
	if _, err := supervisor.Start(context.Background(), load); err != nil {
		t.Fatalf("start virtual machine: %v", err)
	}
	observed, err := control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil || len(observed.Computer.GuestComputers) != 1 || observed.Computer.GuestComputers[0].Status != string(StatusRunning) {
		t.Fatalf("running guest Computer observation: %+v, %v", observed.Computer.GuestComputers, err)
	}
	if _, err := supervisor.Stop(context.Background(), load); err != nil {
		t.Fatalf("stop virtual machine: %v", err)
	}
	observed, err = control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil || observed.Computer.GuestComputers[0].Status != string(StatusStopped) {
		t.Fatalf("stopped guest Computer observation: %+v, %v", observed.Computer.GuestComputers, err)
	}
}
