package runtime

import (
	"path/filepath"
	"testing"
)

func TestVMRegistryManifestValidates(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	var found *Manifest
	for _, m := range catalog.List() {
		if m.ServiceID == "vm-benign-linux" {
			m := m
			found = &m
			break
		}
	}
	if found == nil {
		for _, m := range catalog.List() {
			t.Logf("manifest: id=%s service=%s name=%s", m.ID, m.ServiceID, m.Name)
		}
		t.Fatal("vm-benign-linux manifest not loaded")
	}
	driver, ok := found.Hosts[HostDesktop]
	if !ok {
		t.Fatal("expected desktop host target")
	}
	if driver.Driver == nil || driver.Driver.Kind != DriverVirtualMachine {
		t.Fatalf("expected virtual-machine driver, got %+v", driver.Driver)
	}
	if driver.Driver.Hypervisor != HypervisorQEMU {
		t.Fatalf("expected qemu hypervisor, got %s", driver.Driver.Hypervisor)
	}
	if driver.Driver.Disk != "40G" {
		t.Fatalf("expected disk 40G, got %s", driver.Driver.Disk)
	}
	if driver.Driver.GuestHealth == nil || driver.Driver.GuestHealth.Kind != "tcp" {
		t.Fatalf("expected tcp guest health, got %+v", driver.Driver.GuestHealth)
	}
	if len(driver.Driver.Endpoints) != 2 {
		t.Fatalf("expected 2 endpoints, got %d", len(driver.Driver.Endpoints))
	}
	if driver.Driver.Snapshot == nil || !driver.Driver.Snapshot.Enabled {
		t.Fatalf("expected snapshot enabled, got %+v", driver.Driver.Snapshot)
	}
}
