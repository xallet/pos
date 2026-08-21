package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGuestEnrollmentClaimsBindsAndPublishesInventory(t *testing.T) {
	parentStore, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "parent", "state.json"))
	if err != nil {
		t.Fatalf("create parent store: %v", err)
	}
	defer parentStore.ControlPlane().Close()
	parentControl := parentStore.ControlPlane()
	if _, err := parentControl.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure parent entity: %v", err)
	}
	parentInventory, err := parentControl.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish parent Computer: %v", err)
	}
	now := time.Now().UTC()
	virtualizerID := virtualizerManagerID(string(HypervisorQEMU))
	parentInventory.Managers = append(parentInventory.Managers, HostRuntimeManager{
		Schema: "xallet.runtime.manager.v1", ID: virtualizerID, Name: "QEMU", ManagerType: "virtualizer",
		Capabilities: []string{"virtualization.manage", "virtualization.qemu"}, Ownership: "observed", ObservedAt: now,
	})
	parentInventory.Packages = append(parentInventory.Packages, HostRuntimePackage{
		Schema: "xallet.runtime.package.v1", ID: virtualizerPackageID(string(HypervisorQEMU)), Name: "QEMU Virtualization",
		Kind: "virtualization", ManagerID: virtualizerID, Capabilities: []string{"virtualization.qemu"}, ObservedAt: now,
	})
	if err := parentControl.applyHostRuntimeInventory(parentInventory); err != nil {
		t.Fatalf("publish parent virtualizer: %v", err)
	}
	guest, err := parentControl.ObserveLocalGuestComputer("guest-vm-load", virtualizerID, HypervisorQEMU, StatusRunning)
	if err != nil {
		t.Fatalf("observe running guest Computer: %v", err)
	}

	parentSupervisor := NewSupervisor(t.TempDir(), HostDesktop, parentStore, &fakeRunner{})
	parentServer := NewServer(HostDesktop, NewCatalog(nil), parentStore, parentSupervisor)
	parentHTTP := httptest.NewServer(parentServer.Routes())
	defer parentHTTP.Close()
	parentServer.SetControlAdvertiseURL(parentHTTP.URL)

	request := httptest.NewRequest(http.MethodPost, "/api/nodes/"+url.PathEscape(parentInventory.NodeID)+"/computer/guests/"+url.PathEscape(guest.ID)+"/enrollment", bytes.NewBufferString(`{}`))
	response := httptest.NewRecorder()
	parentServer.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create guest enrollment: status=%d body=%s", response.Code, response.Body.String())
	}
	var bootstrap GuestEnrollmentBootstrap
	if err := json.NewDecoder(response.Body).Decode(&bootstrap); err != nil {
		t.Fatalf("decode guest enrollment bootstrap: %v", err)
	}
	if bootstrap.Token == "" || bootstrap.GuestComputerID != guest.ID || bootstrap.ParentNodeID != parentInventory.NodeID {
		t.Fatalf("unexpected guest enrollment bootstrap: %+v", bootstrap)
	}

	guestStore, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "guest", "state.json"))
	if err != nil {
		t.Fatalf("create guest store: %v", err)
	}
	defer guestStore.ControlPlane().Close()
	guestSupervisor := NewSupervisor(t.TempDir(), HostDesktop, guestStore, &fakeRunner{})
	podman := EngineInventory{EngineID: EnginePodman, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}, ObservedAt: now}
	guestSupervisor.SetOCIRuntime(NewEngineRegistry(staticEngineProbe{inventory: podman}), NewContainerEngineRegistry())
	guestServer := NewServer(HostDesktop, NewCatalog(nil), guestStore, guestSupervisor)
	guestNode, err := guestServer.ClaimGuestEnrollment(context.Background(), bootstrap)
	if err != nil {
		t.Fatalf("claim guest enrollment: %v", err)
	}
	if guestNode.TrustLevel != NodeTrustTrusted || guestNode.EntityID != "entity-main" {
		t.Fatalf("expected admitted trusted guest host, got %+v", guestNode)
	}

	admitted, err := parentControl.GetHostRuntimeInventory(parentInventory.NodeID)
	if err != nil {
		t.Fatalf("read admitted parent Computer: %v", err)
	}
	if len(admitted.Computer.GuestComputers) != 1 || admitted.Computer.GuestComputers[0].HostNodeID != guestNode.NodeID {
		t.Fatalf("expected guest Computer binding, got %+v", admitted.Computer.GuestComputers)
	}
	guestInventory, err := parentControl.GetHostRuntimeInventory(guestNode.NodeID)
	if err != nil || len(guestInventory.Engines) != 1 || guestInventory.Engines[0].EngineID != EnginePodman {
		t.Fatalf("expected signed guest OCI inventory at parent: %+v, %v", guestInventory, err)
	}
	resolved, err := parentControl.ResolveGuestOCIContainerRuntime(guest.ID, EnginePodman)
	if err != nil || resolved.ComputerNodeID != guestNode.NodeID || resolved.GuestComputerID != guest.ID {
		t.Fatalf("resolve admitted guest OCI runtime: %+v, %v", resolved, err)
	}
}

func TestQEMUVirtualMachineReceivesGuestEnrollmentFirmwareBootstrap(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish parent Computer: %v", err)
	}
	now := time.Now().UTC()
	managerID := virtualizerManagerID(string(HypervisorQEMU))
	inventory.Managers = append(inventory.Managers, HostRuntimeManager{
		Schema: "xallet.runtime.manager.v1", ID: managerID, Name: "QEMU", ManagerType: "virtualizer",
		Capabilities: []string{"virtualization.manage", "virtualization.qemu"}, Ownership: "observed", ObservedAt: now,
	})
	inventory.Packages = append(inventory.Packages, HostRuntimePackage{
		Schema: "xallet.runtime.package.v1", ID: virtualizerPackageID(string(HypervisorQEMU)), Name: "QEMU Virtualization",
		Kind: "virtualization", ManagerID: managerID, Capabilities: []string{"virtualization.qemu"}, ObservedAt: now,
	})
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("publish parent virtualizer: %v", err)
	}
	load := virtualMachineTestLoad(HypervisorQEMU)
	manager := newFakeVirtualMachineManager(HypervisorQEMU)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetVirtualMachineManagers(map[VMHypervisor]VirtualMachineManager{HypervisorQEMU: manager})
	server := NewServer(HostDesktop, NewCatalog([]Manifest{load}), store, supervisor)
	server.SetControlAdvertiseURL("https://parent.example")
	if _, err := supervisor.Start(context.Background(), load); err != nil {
		t.Fatalf("start guest virtual machine: %v", err)
	}
	if len(manager.starts) != 1 || manager.starts[0].GuestEnrollmentPath == "" {
		t.Fatalf("expected QEMU guest bootstrap path, got %+v", manager.starts)
	}
	bootstrapPath := manager.starts[0].GuestEnrollmentPath
	body, err := os.ReadFile(bootstrapPath)
	if err != nil {
		t.Fatalf("read parent-side bootstrap: %v", err)
	}
	bootstrap, err := ParseGuestEnrollmentBootstrap(body)
	if err != nil || bootstrap.GuestComputerID != guestComputerID(load.ID) || bootstrap.ClaimURL != "https://parent.example/api/pairing/claim" {
		t.Fatalf("unexpected VM bootstrap: %+v, %v", bootstrap, err)
	}
	args, err := qemuRuntimeArgs(manager.starts[0], "arm64")
	if err != nil {
		t.Fatalf("build QEMU arguments: %v", err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "name=opt/xallet/guest-enrollment,file="+bootstrapPath) || strings.Contains(joined, bootstrap.Token) {
		t.Fatalf("expected firmware bootstrap file without token exposure, args=%v", args)
	}
	supervisor.ClearVirtualMachineGuestEnrollment(load.ID)
	if _, err := os.Stat(bootstrapPath); !os.IsNotExist(err) {
		t.Fatalf("expected consumed parent bootstrap to be removed, stat err=%v", err)
	}
}
