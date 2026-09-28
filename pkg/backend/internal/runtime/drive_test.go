package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCreateDriveAndList(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	drive, err := su.CreateDrive(context.Background(), "google-drive", "Drive", "/Apps/Xallet", "secrets:drive-token", []string{DriveCapReadWrite})
	if err != nil {
		t.Fatalf("create drive: %v", err)
	}
	if drive.Provider != "google-drive" || drive.Status != DriveLinked {
		t.Fatalf("unexpected drive: %+v", drive)
	}
	drives := su.ListDrives()
	if len(drives) != 1 || drives[0].ID != drive.ID {
		t.Fatalf("unexpected drives list: %v", drives)
	}

	if _, err := su.CreateDrive(context.Background(), "", "x", "", "", nil); err == nil {
		t.Fatal("expected error without provider")
	}
}

func TestDrivePersistsAcrossStore(t *testing.T) {
	root := t.TempDir()
	store, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), DefaultStatePath(root), StateBackendFS)
	if err != nil {
		t.Fatalf("persistent store: %v", err)
	}
	su := NewSupervisor(root, HostDesktop, store, &fakeRunner{})
	drive, err := su.CreateDrive(context.Background(), "dropbox", "Dropbox", "/", "secrets:db", nil)
	if err != nil {
		t.Fatalf("create drive: %v", err)
	}

	restored, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), DefaultStatePath(root), StateBackendFS)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	got, err := restored.GetDrive(drive.ID)
	if err != nil {
		t.Fatalf("load persisted drive: %v", err)
	}
	if got.Provider != "dropbox" || got.Name != "Dropbox" {
		t.Fatalf("unexpected persisted drive: %+v", got)
	}
}

func TestDriveBackedDiskAndMountCommand(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})

	drive, err := su.CreateDrive(context.Background(), "box", "Box", "/Apps", "secrets:box", nil)
	if err != nil {
		t.Fatalf("create drive: %v", err)
	}
	disk, err := su.CreateDiskFromDrive(context.Background(), "box-cache", drive.ID)
	if err != nil {
		t.Fatalf("create drive disk: %v", err)
	}
	if disk.Placement != DiskDrive || disk.DriveID != drive.ID || disk.Source != "drive:"+drive.ID || disk.Format != "drive" {
		t.Fatalf("unexpected drive disk: %+v", disk)
	}

	command, err := su.DriveDiskMountCommand(disk.ID)
	if err != nil {
		t.Fatalf("mount command: %v", err)
	}
	if !strings.HasPrefix(command, "rclone mount box:/Apps ") {
		t.Fatalf("unexpected mount command %q", command)
	}

	// Deleting an in-use drive must fail; deleting the disk first allows it.
	if err := su.DeleteDrive(context.Background(), drive.ID); err != ErrDriveInUse {
		t.Fatalf("expected ErrDriveInUse, got %v", err)
	}
	if err := su.DeleteDisk(context.Background(), disk.ID); err != nil {
		t.Fatalf("delete drive disk: %v", err)
	}
	if err := su.DeleteDrive(context.Background(), drive.ID); err != nil {
		t.Fatalf("delete drive after disk removed: %v", err)
	}
}

func TestDriveAPI(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, supervisor)

	req := httptest.NewRequest(http.MethodPost, "/api/drives",
		strings.NewReader(`{"provider":"onedrive","name":"OneDrive","rootFolder":"/"}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/drives", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 list, got %d", res.Code)
	}
}

func TestDriveMountLifecycle(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	manager := newFakeProcessManager()
	supervisor.SetProcessManager(manager)

	drive, err := supervisor.CreateDrive(context.Background(), "box", "Box", "/Apps", "secrets:box", nil)
	if err != nil {
		t.Fatalf("create drive: %v", err)
	}
	disk, err := supervisor.CreateDiskFromDrive(context.Background(), "box-cache", drive.ID)
	if err != nil {
		t.Fatalf("create drive disk: %v", err)
	}
	if err := os.MkdirAll(disk.HostPath, 0o700); err != nil {
		t.Fatalf("create mount point: %v", err)
	}

	// Mount spikes a supervised rclone mount process and records the grant.
	mount, err := supervisor.MountDriveDisk(context.Background(), disk.ID, "grant-1")
	if err != nil {
		t.Fatalf("mount drive disk: %v", err)
	}
	if mount.Status != DriveMountMounted || mount.Adapter != "rclone" || mount.GrantID != "grant-1" {
		t.Fatalf("unexpected drive mount %+v", mount)
	}
	if len(manager.starts) != 1 {
		t.Fatalf("expected one mount process start, got %d", len(manager.starts))
	}
	args := manager.starts[0].Args
	if args[0] != "mount" || args[len(args)-1] != "off" {
		t.Fatalf("unexpected rclone argv %v", args)
	}
	foundMountPoint := false
	for _, arg := range args {
		if arg == disk.HostPath {
			foundMountPoint = true
			break
		}
	}
	if !foundMountPoint {
		t.Fatalf("expected rclone argv to include mount point %s, got %v", disk.HostPath, args)
	}

	// An active mount refuses a second one.
	if _, err := supervisor.MountDriveDisk(context.Background(), disk.ID, ""); err != ErrDriveMountActive {
		t.Fatalf("expected ErrDriveMountActive, got %v", err)
	}

	// A mounted drive disk can be attached to a container load, and the
	// mounted host path is surfaced as a bind volume.
	oci := Manifest{
		ID: "oci-app", ServiceID: "app",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverOCI, Image: "example"}}},
	}
	_ = store.SetStatus(oci.ID, StatusStopped, "")
	if err := supervisor.AttachDisk(context.Background(), disk.ID, oci.ID, "/data"); err != nil {
		t.Fatalf("attach mounted drive disk: %v", err)
	}
	volumes := supervisor.diskVolumesForLoad(oci.ID)
	if len(volumes) != 1 || volumes[0].Source != disk.HostPath || volumes[0].Target != "/data" {
		t.Fatalf("unexpected drive disk volume %v", volumes)
	}

	// Unmount tears the process down and flips the record.
	unmounted, err := supervisor.UnmountDriveDisk(context.Background(), disk.ID)
	if err != nil {
		t.Fatalf("unmount drive disk: %v", err)
	}
	if unmounted.Status != DriveMountUnmounted {
		t.Fatalf("unexpected unmounted record %+v", unmounted)
	}
	// Attachment without a mount must now be refused.
	if err := supervisor.DetachDisk(context.Background(), disk.ID, oci.ID); err != nil {
		t.Fatalf("detach drive disk: %v", err)
	}
	if err := supervisor.AttachDisk(context.Background(), disk.ID, oci.ID, "/data"); !errors.Is(err, ErrDriveNotMounted) {
		t.Fatalf("expected ErrDriveNotMounted when attaching unmounted drive disk, got %v", err)
	}
}

func TestDriveMountPersistsAcrossStore(t *testing.T) {
	root := t.TempDir()
	store, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), DefaultStatePath(root), StateBackendFS)
	if err != nil {
		t.Fatalf("persistent store: %v", err)
	}
	supervisor := NewSupervisor(root, HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(newFakeProcessManager())

	drive, err := supervisor.CreateDrive(context.Background(), "dropbox", "Dropbox", "/x", "secrets:db", nil)
	if err != nil {
		t.Fatalf("create drive: %v", err)
	}
	disk, err := supervisor.CreateDiskFromDrive(context.Background(), "db-cache", drive.ID)
	if err != nil {
		t.Fatalf("create drive disk: %v", err)
	}
	if err := os.MkdirAll(disk.HostPath, 0o700); err != nil {
		t.Fatalf("create mount point: %v", err)
	}
	if _, err := supervisor.MountDriveDisk(context.Background(), disk.ID, "grant-9"); err != nil {
		t.Fatalf("mount drive disk: %v", err)
	}

	restored, err := NewStoreWithBackend(HostDesktop, NewCatalog(nil), DefaultStatePath(root), StateBackendFS)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	got, err := restored.GetDriveMount(disk.ID)
	if err != nil {
		t.Fatalf("load persisted drive mount: %v", err)
	}
	if got.Status != DriveMountMounted || got.DriveID != drive.ID || got.MountPoint != disk.HostPath {
		t.Fatalf("unexpected persisted mount %+v", got)
	}
}

func TestDriveMountAPI(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(newFakeProcessManager())
	server := newLegacyInterfaceTestServer(HostDesktop, NewCatalog(nil), store, supervisor)

	drive, err := supervisor.CreateDrive(context.Background(), "box", "Box", "/Apps", "secrets:box", nil)
	if err != nil {
		t.Fatalf("create drive: %v", err)
	}
	disk, err := supervisor.CreateDiskFromDrive(context.Background(), "api-cache", drive.ID)
	if err != nil {
		t.Fatalf("create drive disk: %v", err)
	}
	if err := os.MkdirAll(disk.HostPath, 0o700); err != nil {
		t.Fatalf("create mount point: %v", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/disks/"+disk.ID+"/mount",
		strings.NewReader(`{"grantId":"api-grant"}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 mount, got %d: %s", res.Code, res.Body.String())
	}
	var body struct {
		DriveMount DriveMountRecord `json:"driveMount"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode mount response: %v", err)
	}
	if body.DriveMount.Status != DriveMountMounted {
		t.Fatalf("unexpected mount body %+v", body.DriveMount)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/disks/"+disk.ID+"/unmount", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 unmount, got %d: %s", res.Code, res.Body.String())
	}
}
