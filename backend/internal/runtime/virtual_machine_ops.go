package runtime

import (
	"context"
	"fmt"
	"net"
	"path/filepath"
	"time"
)

// A VMDisk names a concrete qcow2 backing file for a load. The manifest
// `disk` field is a size (e.g. "40G"); the runtime provisions a per-load
// qcow2 file of that size once and reuses it across restarts.
type VMDisk struct {
	Path string
	Size string
}

// vmDiskPath returns the per-load disk image path. The name is neutral
// (.img) because the on-disk format depends on the hypervisor (qcow2 for QEMU,
// raw for Virtualization.framework); the selected Organizer Package writes
// either format to it.
func vmDiskPath(root, loadID string) string {
	return filepath.Join(qemuRuntimeDir(root, loadID), "vm-disk.img")
}

// vmDiskFormat maps a hypervisor to the disk image format it can attach.
// QEMU uses qcow2 (snapshot-aware); Virtualization.framework only reads raw.
func vmDiskFormat(hypervisor VMHypervisor) string {
	switch hypervisor {
	case HypervisorVirtualization:
		return "raw"
	default:
		return "qcow2"
	}
}

// probeVMGuest performs a lightweight reachability check against a guest port
// published to the host loopback. It is the VM equivalent of an HTTP health
// probe: a successful TCP connect implies the guest kernel, networking, and the
// target service are up.
func probeVMGuest(ctx context.Context, address string) error {
	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	_ = conn.Close()
	return nil
}

// guestHealthAddress resolves the host-mapped address to probe for a VM. It
// prefers an explicit guest-health port, then the first published endpoint.
func guestHealthAddress(driver *Driver) (string, bool) {
	if driver != nil && driver.GuestHealth != nil && driver.GuestHealth.Port > 0 {
		return fmt.Sprintf("127.0.0.1:%d", driver.GuestHealth.Port), true
	}
	if driver != nil {
		for _, endpoint := range driver.Endpoints {
			port := endpoint.Published
			if port == 0 {
				port = endpoint.Target
			}
			if port > 0 {
				return fmt.Sprintf("127.0.0.1:%d", port), true
			}
		}
	}
	return "", false
}
