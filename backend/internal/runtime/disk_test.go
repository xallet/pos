package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeVirtualizerDiskPackage struct {
	snapshots map[string][]string
}

func newDiskTestSupervisor(root string, host HostKind, store *Store, runner Runner) *Supervisor {
	supervisor := NewSupervisor(root, host, store, runner)
	supervisor.virtualizerDiskPackage = &fakeVirtualizerDiskPackage{snapshots: map[string][]string{}}
	return supervisor
}

func (p *fakeVirtualizerDiskPackage) CreateDisk(_ context.Context, path, _, _ string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, err
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

func (p *fakeVirtualizerDiskPackage) DeleteDisk(_ context.Context, path string) error {
	return os.RemoveAll(filepath.Dir(path))
}

func (p *fakeVirtualizerDiskPackage) InspectDisk(context.Context, string) (int64, bool, error) {
	return 0, true, nil
}

func (p *fakeVirtualizerDiskPackage) ResizeDisk(context.Context, string, string) error { return nil }

func (p *fakeVirtualizerDiskPackage) CreateSnapshot(_ context.Context, path, name string, retention int) error {
	p.snapshots[path] = append(p.snapshots[path], name)
	if retention > 0 && len(p.snapshots[path]) > retention {
		p.snapshots[path] = p.snapshots[path][len(p.snapshots[path])-retention:]
	}
	return nil
}

func (p *fakeVirtualizerDiskPackage) ListSnapshots(_ context.Context, path string) ([]string, error) {
	return append([]string(nil), p.snapshots[path]...), nil
}

func (p *fakeVirtualizerDiskPackage) RestoreSnapshot(context.Context, string, string) error {
	return nil
}

func TestCreateDiskVMPlacement(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	disk, err := su.CreateDisk(context.Background(), "scratch", "10G", DiskVM)
	if err != nil {
		t.Fatalf("create disk: %v", err)
	}
	if disk.Placement != DiskVM || disk.Format != "qcow2" || disk.Status != DiskReady {
		t.Fatalf("unexpected disk: %+v", disk)
	}
	if !strings.HasSuffix(disk.HostPath, "disk.img") {
		t.Fatalf("unexpected host path %q", disk.HostPath)
	}
	if !strings.HasPrefix(disk.Name, "scratch") {
		t.Fatalf("expected name scratch, got %q", disk.Name)
	}

	got, err := su.GetDisk(disk.ID)
	if err != nil {
		t.Fatalf("get disk: %v", err)
	}
	if got.ID != disk.ID {
		t.Fatalf("persist round-trip failed: %+v != %+v", got, disk)
	}
}

func TestCreateDiskUnsupportedPlacement(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	if _, err := su.CreateDisk(context.Background(), "x", "10G", DiskDrive); err == nil {
		t.Fatal("expected unsupported placement error")
	}
}

func TestDiskSnapshotLifecycle(t *testing.T) {
	runner := &fakeRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, runner)

	disk, err := su.CreateDisk(context.Background(), "snap", "10G", DiskVM)
	if err != nil {
		t.Fatalf("create disk: %v", err)
	}

	if err := su.CreateDiskSnapshot(context.Background(), disk.ID, "base", 2); err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	// Retention prune triggers a list call in fakeRunner.
	if err := su.CreateDiskSnapshot(context.Background(), disk.ID, "two", 2); err != nil {
		t.Fatalf("create second snapshot: %v", err)
	}
	if err := su.RestoreDiskSnapshot(context.Background(), disk.ID, "base"); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	if _, err := su.ListDiskSnapshots(context.Background(), disk.ID); err != nil {
		t.Fatalf("list snapshots: %v", err)
	}

	// A raw disk cannot be snapshotted, and an unattached removal is fine.
	raw := DiskRecord{ID: "raw-1", Placement: DiskVM, Format: "raw", HostPath: "/tmp/raw.img"}
	if err := store.SetDisk(raw); err != nil {
		t.Fatalf("set raw disk: %v", err)
	}
	if err := su.CreateDiskSnapshot(context.Background(), "raw-1", "x", 0); err == nil {
		t.Fatal("expected unsupported for raw disk snapshot")
	}
}

func TestDeleteDiskRefusesWhenAttached(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	disk, err := su.CreateDisk(context.Background(), "busy", "10G", DiskVM)
	if err != nil {
		t.Fatalf("create disk: %v", err)
	}
	stored, _ := store.GetDisk(disk.ID)
	stored.Attachments = []DiskAttachment{{LoadID: "vm-1", Placement: "vm"}}
	if err := store.SetDisk(stored); err != nil {
		t.Fatalf("attach disk: %v", err)
	}
	if err := su.DeleteDisk(context.Background(), disk.ID); err != ErrDiskInUse {
		t.Fatalf("expected ErrDiskInUse, got %v", err)
	}

	stored.Attachments = nil
	if err := store.SetDisk(stored); err != nil {
		t.Fatalf("detach disk: %v", err)
	}
	if err := su.DeleteDisk(context.Background(), disk.ID); err != nil {
		t.Fatalf("expected delete ok, got %v", err)
	}
	if _, err := su.GetDisk(disk.ID); err != ErrDiskNotFound {
		t.Fatalf("expected not found after delete, got %v", err)
	}
}

func TestDiskAPI(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, supervisor)

	req := httptest.NewRequest(http.MethodPost, "/api/disks",
		strings.NewReader(`{"name":"api-disk","size":"5G","placement":"vm"}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/disks", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 list, got %d", res.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/disks",
		strings.NewReader(`{"name":"bad","size":"5G","placement":"drive"}`))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unsupported placement, got %d", res.Code)
	}
}

func TestDiskViewsProjectLoadsAndVolumes(t *testing.T) {
	load := Manifest{
		ID:        "staff-1111-2222-3333-4444",
		ServiceID: "vm-app",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {Enabled: true, Driver: &Driver{
				Kind: DriverVirtualMachine, Hypervisor: HypervisorQEMU, Image: "img", Disk: "20G",
			}},
		},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	su := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	// Mark the VM load running with a persisted disk path.
	_ = store.SetStatus(load.ID, StatusRunning, "running")

	views := su.ListDiskViews()
	byID := map[string]DiskRecord{}
	for _, d := range views {
		byID[d.ID] = d
	}
	if _, ok := byID["vm-disk-"+load.ID]; !ok {
		t.Fatalf("expected vm disk view, got %v", byID)
	}
	if disk, err := su.GetDiskView("vm-disk-" + load.ID); err != nil {
		t.Fatalf("get vm disk view: %v", err)
	} else if disk.Placement != DiskVM || disk.Status != DiskAttached {
		t.Fatalf("unexpected vm disk view: %+v", disk)
	}
	if disk, err := su.GetDiskView("vm-disk-" + load.ID); err != nil || disk.Format != "qcow2" {
		t.Fatalf("vm disk format: %+v %v", disk, err)
	}
	if _, err := su.GetDiskView("missing"); err != ErrDiskNotFound {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestDiskAttachDetachAndVMStartUsesAttachedDisk(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorQEMU)
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeVirtualMachineManager(HypervisorQEMU)
	root := t.TempDir()
	supervisor := newDiskTestSupervisor(root, HostDesktop, store, &fakeRunner{})
	supervisor.SetVirtualMachineManagers(map[VMHypervisor]VirtualMachineManager{HypervisorQEMU: manager})

	disk, err := supervisor.CreateDisk(context.Background(), "attached", "10G", DiskVM)
	if err != nil {
		t.Fatalf("create disk: %v", err)
	}
	// Create the backing image so the attached path exists for VM start.
	if err := os.MkdirAll(filepath.Dir(disk.HostPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(disk.HostPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := supervisor.AttachDisk(context.Background(), disk.ID, load.ID, ""); err != nil {
		t.Fatalf("attach disk: %v", err)
	}
	stored, _ := store.GetDisk(disk.ID)
	if stored.Status != DiskAttached || len(stored.Attachments) != 1 {
		t.Fatalf("unexpected attach state: %+v", stored)
	}

	if err := supervisor.AttachDisk(context.Background(), disk.ID, load.ID, ""); err != nil {
		t.Fatalf("re-attach should be idempotent: %v", err)
	}
	if attached, ok := supervisor.attachedDiskForLoad(load.ID); !ok || attached.ID != disk.ID {
		t.Fatalf("expected attached disk for load, got %+v %v", attached, ok)
	}

	// Starting the VM should boot the attached disk path, not provision a new one.
	if _, err := supervisor.Start(context.Background(), load); err != nil {
		t.Fatalf("start vm with attached disk: %v", err)
	}
	if len(manager.starts) != 1 {
		t.Fatalf("expected one start, got %d", len(manager.starts))
	}
	if manager.starts[0].Disk != disk.HostPath {
		t.Fatalf("VM did not boot the attached disk: %q, want %q", manager.starts[0].Disk, disk.HostPath)
	}

	// Cannot detach while the load is running.
	if err := supervisor.DetachDisk(context.Background(), disk.ID, load.ID); err != ErrDiskInUse {
		t.Fatalf("expected ErrDiskInUse detaching while running, got %v", err)
	}
}

func TestDiskResizeRefusesWhileAttached(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	disk, err := supervisor.CreateDisk(context.Background(), "grow", "10G", DiskVM)
	if err != nil {
		t.Fatalf("create disk: %v", err)
	}
	stored, _ := store.GetDisk(disk.ID)
	stored.Attachments = []DiskAttachment{{LoadID: "vm-1", Placement: "vm"}}
	_ = store.SetDisk(stored)

	if err := supervisor.ResizeDisk(context.Background(), disk.ID, "20G"); err != ErrDiskInUse {
		t.Fatalf("expected ErrDiskInUse while attached, got %v", err)
	}

	stored.Attachments = nil
	_ = store.SetDisk(stored)
	if err := supervisor.ResizeDisk(context.Background(), disk.ID, "20G"); err != nil {
		t.Fatalf("resize detached disk: %v", err)
	}
	resized, _ := store.GetDisk(disk.ID)
	if resized.Size != "20G" {
		t.Fatalf("expected resized size 20G, got %q", resized.Size)
	}
}

func TestCreateHostAndOCIDisks(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	hostDisk, err := su.CreateDisk(context.Background(), "webdir", "", DiskHost)
	if err != nil {
		t.Fatalf("create host disk: %v", err)
	}
	if hostDisk.Format != "directory" || hostDisk.Placement != DiskHost {
		t.Fatalf("unexpected host disk: %+v", hostDisk)
	}
	info, err := os.Stat(hostDisk.HostPath)
	if err != nil || !info.IsDir() {
		t.Fatalf("host disk should be a directory: %v %v", info, err)
	}
	if !hostDisk.UsageAvailable {
		t.Fatal("host directory usage should be observable via statfs")
	}

	ociDisk, err := su.CreateDisk(context.Background(), "oci-data", "", DiskOCI)
	if err != nil {
		t.Fatalf("create oci disk: %v", err)
	}
	if ociDisk.Placement != DiskOCI || ociDisk.Format != "directory" {
		t.Fatalf("unexpected oci disk: %+v", ociDisk)
	}
	if ociDisk.HostPath == hostDisk.HostPath {
		t.Fatal("oci and host disks must not share a backing path")
	}
}

func TestAttachHostAndOCIDisksInjectIntoLoads(t *testing.T) {
	proc := Manifest{
		ID: "process-load", ServiceID: "proc",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverProcess, Command: "echo hi"}}},
	}
	oci := Manifest{
		ID: "oci-load", ServiceID: "app",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example"}}},
	}
	catalog := NewCatalog([]Manifest{proc, oci})
	store := NewStore(HostDesktop, catalog)
	su := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	hostDisk, err := su.CreateDisk(context.Background(), "webroot", "", DiskHost)
	if err != nil {
		t.Fatalf("create host disk: %v", err)
	}
	if err := su.AttachDisk(context.Background(), hostDisk.ID, proc.ID, ""); err != nil {
		t.Fatalf("attach host disk to process: %v", err)
	}
	env := su.diskEnvironmentForLoad(proc.ID)
	if env["XALLET_DISK_WEBROOT"] != hostDisk.HostPath {
		t.Fatalf("expected injected env, got %v", env)
	}
	// Attaching a host disk to an OCI load must fail.
	if err := su.AttachDisk(context.Background(), hostDisk.ID, oci.ID, ""); err == nil {
		t.Fatal("expected host disk attach to oci load to fail")
	}

	ociDisk, err := su.CreateDisk(context.Background(), "appdata", "", DiskOCI)
	if err != nil {
		t.Fatalf("create oci disk: %v", err)
	}
	if err := su.AttachDisk(context.Background(), ociDisk.ID, oci.ID, "/var/lib/app"); err != nil {
		t.Fatalf("attach oci disk: %v", err)
	}
	volumes := su.diskVolumesForLoad(oci.ID)
	if len(volumes) != 1 || volumes[0].Source != ociDisk.HostPath || volumes[0].Target != "/var/lib/app" {
		t.Fatalf("expected oci bind volume, got %v", volumes)
	}
	if env := su.diskEnvironmentForLoad(oci.ID); env["XALLET_DISK_APPDATA"] != ociDisk.HostPath {
		t.Fatalf("expected oci disk env injection, got %v", env)
	}

	// Detach removes the injection.
	if err := su.DetachDisk(context.Background(), ociDisk.ID, oci.ID); err != nil {
		t.Fatalf("detach oci disk: %v", err)
	}
	if len(su.diskVolumesForLoad(oci.ID)) != 0 {
		t.Fatal("expected no volumes after detach")
	}
}

func TestDiskEnvironmentKey(t *testing.T) {
	if key := diskEnvironmentKey("my disk-data"); key != "XALLET_DISK_MY_DISK_DATA" {
		t.Fatalf("unexpected env key %q", key)
	}
}
