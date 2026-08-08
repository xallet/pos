package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateDiskVMPlacement(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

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
	su := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	if _, err := su.CreateDisk(context.Background(), "x", "10G", DiskDrive); err == nil {
		t.Fatal("expected unsupported placement error")
	}
}

func TestDiskSnapshotLifecycle(t *testing.T) {
	runner := &fakeRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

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
	su := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	disk, err := su.CreateDisk(context.Background(), "busy", "10G", DiskVM)
	if err != nil {
		t.Fatalf("create disk: %v", err)
	}
	stored, _ := store.GetDisk(disk.ID)
	stored.Attachments = []DiskAttachment{{WorkloadID: "vm-1", Placement: "vm"}}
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
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)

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

func TestDiskViewsProjectWorkloadsAndVolumes(t *testing.T) {
	workload := Manifest{
		ID:        "staff-1111-2222-3333-4444",
		ServiceID: "vm-app",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {Enabled: true, Driver: &Driver{
				Kind: DriverVirtualMachine, Hypervisor: HypervisorQEMU, Image: "img", Disk: "20G",
			}},
		},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{workload}))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	// Mark the VM workload running with a persisted disk path.
	_ = store.SetStatus(workload.ID, StatusRunning, "running")

	views := su.ListDiskViews()
	byID := map[string]DiskRecord{}
	for _, d := range views {
		byID[d.ID] = d
	}
	if _, ok := byID["vm-disk-"+workload.ID]; !ok {
		t.Fatalf("expected vm disk view, got %v", byID)
	}
	if disk, err := su.GetDiskView("vm-disk-" + workload.ID); err != nil {
		t.Fatalf("get vm disk view: %v", err)
	} else if disk.Placement != DiskVM || disk.Status != DiskAttached {
		t.Fatalf("unexpected vm disk view: %+v", disk)
	}
	if disk, err := su.GetDiskView("vm-disk-" + workload.ID); err != nil || disk.Format != "qcow2" {
		t.Fatalf("vm disk format: %+v %v", disk, err)
	}
	if _, err := su.GetDiskView("missing"); err != ErrDiskNotFound {
		t.Fatalf("expected not found, got %v", err)
	}
}
