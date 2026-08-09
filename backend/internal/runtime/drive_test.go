package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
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
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)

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
