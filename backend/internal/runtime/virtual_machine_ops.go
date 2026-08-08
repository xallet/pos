package runtime

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A VMDisk names a concrete qcow2 backing file for a workload. The manifest
// `disk` field is a size (e.g. "40G"); the runtime provisions a per-workload
// qcow2 file of that size once and reuses it across restarts.
type VMDisk struct {
	Path string
	Size string
}

// vmDiskPath returns the per-workload disk image path. The name is neutral
// (.img) because the on-disk format depends on the hypervisor (qcow2 for QEMU,
// raw for Virtualization.framework); qemu-img writes either format to it.
func vmDiskPath(root, workloadID string) string {
	return filepath.Join(qemuRuntimeDir(root, workloadID), "vm-disk.img")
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

// prepareVirtualMachineDisk provisions a fresh disk image of the requested size
// when one does not already exist, using the format the selected hypervisor can
// read. Existing disks are reused regardless of format.
func prepareVirtualMachineDisk(ctx context.Context, root, workloadID, size, format string, runner Runner) (string, bool, error) {
	if strings.TrimSpace(size) == "" {
		return "", false, nil
	}
	path := vmDiskPath(root, workloadID)
	if _, err := os.Stat(path); err == nil {
		return path, false, nil
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", false, err
	}
	if _, err := runner.Run(ctx, directory, nil, "qemu-img", "create", "-f", format, path, size); err != nil {
		return "", false, fmt.Errorf("create virtual machine disk: %w", err)
	}
	return path, true, nil
}

// createVMSnapshot snapshots a qcow2 disk and prunes beyond retention. Names
// are idempotent per snapshot name; creating the same name replaces it.
func createVMSnapshot(ctx context.Context, disk, name string, retention int, runner Runner) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("snapshot name is required")
	}
	if _, err := runner.Run(ctx, "", nil, "qemu-img", "snapshot", "-c", name, disk); err != nil {
		return fmt.Errorf("create snapshot: %w", err)
	}
	if retention > 0 {
		names, err := listVMSnapshots(ctx, disk, runner)
		if err != nil {
			return err
		}
		if len(names) > retention {
			for _, prune := range names[:len(names)-retention] {
				if prune == name {
					continue
				}
				_, _ = runner.Run(ctx, disk, nil, "qemu-img", "snapshot", "-d", prune, disk)
			}
		}
	}
	return nil
}

// listVMSnapshots returns snapshot image names in creation order.
func listVMSnapshots(ctx context.Context, disk string, runner Runner) ([]string, error) {
	output, err := runner.Run(ctx, disk, nil, "qemu-img", "snapshot", "-l", disk)
	if err != nil {
		return nil, fmt.Errorf("list snapshots: %w", err)
	}
	return parseVMSnapshotImageNames(string(output)), nil
}

// restoreVMSnapshot applies a named snapshot to the disk. It fails when the
// workload is running because qemu-img cannot mutate a live-backing file.
func restoreVMSnapshot(ctx context.Context, disk, name string, runner Runner) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("snapshot name is required")
	}
	if _, err := runner.Run(ctx, disk, nil, "qemu-img", "snapshot", "-a", name, disk); err != nil {
		return fmt.Errorf("restore snapshot: %w", err)
	}
	return nil
}

// parseVMSnapshotImageNames extracts snapshot names from `qemu-img snapshot -l`
// output (header plus tagged table rows).
func parseVMSnapshotImageNames(output string) []string {
	var names []string
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "Snapshot list:") || strings.HasPrefix(line, "ID  TAG") ||
			strings.HasPrefix(line, "tag name") || strings.HasPrefix(line, "qemu-img version") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		// Skip the numeric ID column; the tagged image name follows it.
		if _, err := toInt(fields[0]); err != nil {
			continue
		}
		names = append(names, fields[1])
	}
	return names
}

func toInt(value string) (int, error) {
	parsed := 0
	for _, char := range value {
		if char < '0' || char > '9' {
			return 0, fmt.Errorf("not an int")
		}
		parsed = parsed*10 + int(char-'0')
	}
	return parsed, nil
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
