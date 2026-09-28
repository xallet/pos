package runtime

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrDiskNotFound    = errors.New("disk not found")
	ErrDiskInUse       = errors.New("disk is in use")
	ErrDiskUnsupported = errors.New("unsupported disk placement or format")
)

type DiskStatus string

const (
	DiskPlanned  DiskStatus = "planned"
	DiskReady    DiskStatus = "ready"
	DiskAttached DiskStatus = "attached"
	DiskReleased DiskStatus = "released"
	DiskFailed   DiskStatus = "failed"
)

type DiskPlacement string

const (
	// DiskVM places a disk image usable by a virtual-machine load.
	DiskVM DiskPlacement = "vm"
	// DiskOCI and DiskHost are added in later milestones; the enum is reserved
	// so the control-plane contract stays stable.
	DiskOCI   DiskPlacement = "oci"
	DiskHost  DiskPlacement = "host"
	DiskDrive DiskPlacement = "drive"
)

type DiskRecord struct {
	ID                string           `json:"id"`
	EntityID          string           `json:"entityId,omitempty"`
	Name              string           `json:"name"`
	Size              string           `json:"size"`
	Format            string           `json:"format"`
	Placement         DiskPlacement    `json:"placement"`
	Source            string           `json:"source"`
	DriveID           string           `json:"driveId,omitempty"`
	Status            DiskStatus       `json:"status"`
	HostPath          string           `json:"hostPath,omitempty"`
	SnapshotRetention int              `json:"snapshotRetention,omitempty"`
	Attachments       []DiskAttachment `json:"attachments"`
	UsageBytes        int64            `json:"usageBytes,omitempty"`
	UsageAvailable    bool             `json:"usageAvailable,omitempty"`
	LastError         string           `json:"lastError,omitempty"`
	CreatedAt         time.Time        `json:"createdAt"`
	UpdatedAt         time.Time        `json:"updatedAt"`
}

type DiskAttachment struct {
	LoadID     string    `json:"loadId"`
	Placement  string    `json:"placement"`
	Target     string    `json:"target,omitempty"`
	ReadOnly   bool      `json:"readOnly,omitempty"`
	AttachedAt time.Time `json:"attachedAt"`
}

// diskBaseDir is the per-disk backing directory under the loads tree.
func diskBaseDir(root, diskID string) string {
	cleaned := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "..", "_").Replace(diskID)
	if cleaned == "" {
		cleaned = "disk"
	}
	return filepath.Join(root, "loads", "disks", cleaned)
}

// diskPath is the backing image path for a managed vm disk.
func diskPath(root, diskID string) string {
	return filepath.Join(diskBaseDir(root, diskID), "disk.img")
}

func cloneDisk(record DiskRecord) DiskRecord {
	record.Attachments = append([]DiskAttachment(nil), record.Attachments...)
	return record
}

func (s *Store) SetDisk(record DiskRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disks == nil {
		s.disks = map[string]DiskRecord{}
	}
	record.UpdatedAt = time.Now().UTC()
	s.disks[record.ID] = cloneDisk(record)
	return s.persistLocked()
}

func (s *Store) GetDisk(id string) (DiskRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.disks[id]
	if !ok {
		return DiskRecord{}, ErrDiskNotFound
	}
	return cloneDisk(record), nil
}

func (s *Store) ListDisks() []DiskRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	disks := make([]DiskRecord, 0, len(s.disks))
	for _, record := range s.disks {
		disks = append(disks, cloneDisk(record))
	}
	sort.Slice(disks, func(i, j int) bool { return disks[i].ID < disks[j].ID })
	return disks
}

func (s *Store) RemoveDisk(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.disks[id]; !ok {
		return ErrDiskNotFound
	}
	delete(s.disks, id)
	return s.persistLocked()
}

func (s *Store) diskAttached(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.disks[id]
	if !ok {
		return false
	}
	return len(record.Attachments) > 0
}

// CreateDisk provisions a managed disk. The vm placement is backed by a qcow2
// image created by the selected virtualizer Organizer Package and supports
// snapshots.
func (s *Supervisor) CreateDisk(ctx context.Context, name, size string, placement DiskPlacement) (DiskRecord, error) {
	record := DiskRecord{
		ID:        uuid.NewString(),
		Name:      strings.TrimSpace(name),
		Size:      strings.TrimSpace(size),
		Format:    diskFormatForPlacement(placement),
		Placement: placement,
		Source:    "scratch",
		Status:    DiskPlanned,
		CreatedAt: time.Now().UTC(),
	}
	if record.Name == "" {
		record.Name = "disk-" + record.ID[:8]
	}
	if record.Placement == "" {
		record.Placement = DiskVM
	}
	switch record.Placement {
	case DiskVM:
		record.Format = "qcow2"
	case DiskHost, DiskOCI:
		record.Format = "directory"
	default:
		return DiskRecord{}, fmt.Errorf("%w: unsupported placement %s", ErrDiskUnsupported, record.Placement)
	}

	// Provision the real backing: qcow2 image for vm, a directory for
	// host/oci. host/oci have no fixed size (unbounded directory storage).
	switch record.Placement {
	case DiskVM:
		record.HostPath = diskPath(s.root, record.ID)
		if s.virtualizerDiskPackage == nil {
			return DiskRecord{}, fmt.Errorf("%w: virtualizer Organizer Package is not selected", ErrDiskUnsupported)
		}
		if _, err := s.virtualizerDiskPackage.CreateDisk(ctx, record.HostPath, record.Size, "qcow2"); err != nil {
			return DiskRecord{}, fmt.Errorf("create disk image: %w", err)
		}
	case DiskHost, DiskOCI:
		record.HostPath = diskBaseDir(s.root, record.ID)
		if err := (LocalXSI{}).EnsureVolume(ctx, record.HostPath, nil); err != nil {
			return DiskRecord{}, fmt.Errorf("create disk directory: %w", err)
		}
	}
	record.Status = DiskReady
	record.UsageBytes, record.UsageAvailable = s.diskUsageBytes(ctx, record)
	if err := s.store.SetDisk(record); err != nil {
		return DiskRecord{}, err
	}
	return cloneDisk(record), nil
}

func diskFormatForPlacement(placement DiskPlacement) string {
	switch placement {
	case DiskVM:
		return "qcow2"
	default:
		return "directory"
	}
}

// diskUsageBytes reports used bytes when the selected Package can observe
// them for a vm disk, or through the kernel's directory observation for a
// host/oci directory.
func (s *Supervisor) diskUsageBytes(ctx context.Context, disk DiskRecord) (int64, bool) {
	switch disk.Placement {
	case DiskVM:
		if disk.HostPath == "" || s.virtualizerDiskPackage == nil {
			return 0, false
		}
		usage, available, err := s.virtualizerDiskPackage.InspectDisk(ctx, disk.HostPath)
		if err != nil {
			return 0, false
		}
		return usage, available
	case DiskHost, DiskOCI:
		return s.observeFilesystemUsage(ctx, disk.HostPath)
	default:
		return 0, false
	}
}

func (s *Supervisor) GetDisk(id string) (DiskRecord, error) {
	return s.store.GetDisk(id)
}

func (s *Supervisor) ListDisks() []DiskRecord {
	return s.store.ListDisks()
}

// DeleteDisk removes a managed disk, refusing when it is attached to a load
// or still mounted for a drive-backed disk.
func (s *Supervisor) DeleteDisk(ctx context.Context, id string) error {
	if s.store.diskAttached(id) {
		return ErrDiskInUse
	}
	record, err := s.store.GetDisk(id)
	if err != nil {
		return err
	}
	if mount, mountErr := s.store.GetDriveMount(id); mountErr == nil && mount.Status == DriveMountMounted {
		return ErrDriveMountActive
	}
	if record.Placement == DiskVM {
		if strings.TrimSpace(record.HostPath) == "" {
			return fmt.Errorf("%w: vm disk has no host path", ErrDiskUnsupported)
		}
		if s.virtualizerDiskPackage == nil {
			return fmt.Errorf("%w: virtualizer Organizer Package is not selected", ErrDiskUnsupported)
		}
		if err := s.virtualizerDiskPackage.DeleteDisk(ctx, record.HostPath); err != nil {
			return fmt.Errorf("delete disk image: %w", err)
		}
	} else {
		// Host and OCI directory storage uses the local XSI provider for the
		// exact managed directory; virtualizer disk mechanics are Package-owned
		// above.
		if err := (LocalXSI{}).RemoveVolume(ctx, record.HostPath); err != nil {
			return fmt.Errorf("delete disk directory: %w", err)
		}
	}
	if _, getErr := s.store.GetDriveMount(id); getErr == nil {
		_ = s.store.RemoveDriveMount(id)
	}
	return s.store.RemoveDisk(id)
}

// attachedDiskForLoad returns the managed disk attached to a load, if
// any. A load may attach at most one disk for now.
func (s *Supervisor) attachedDiskForLoad(loadID string) (DiskRecord, bool) {
	for _, disk := range s.store.ListDisks() {
		for _, attachment := range disk.Attachments {
			if attachment.LoadID == loadID {
				return disk, true
			}
		}
	}
	return DiskRecord{}, false
}

// AttachDisk records that a disk backs a load and describes how it is
// surfaced: a vm disk boots the guest image, a host disk is injected into a
// process load's environment, and an oci disk is bind-mounted into a
// container at target (defaulting to /data). The load must not be running
// at attach time.
func (s *Supervisor) AttachDisk(ctx context.Context, id, loadID, target string) error {
	disk, err := s.store.GetDisk(id)
	if err != nil {
		return err
	}
	if err := s.validateDiskAttachment(disk, loadID); err != nil {
		return err
	}
	target = strings.TrimSpace(target)
	if disk.Placement == DiskOCI && target == "" {
		target = "/data"
	}
	for _, attachment := range disk.Attachments {
		if attachment.LoadID == loadID {
			return nil // already attached
		}
	}
	disk.Attachments = append(disk.Attachments, DiskAttachment{
		LoadID:     loadID,
		Placement:  string(disk.Placement),
		Target:     target,
		AttachedAt: time.Now().UTC(),
	})
	disk.Status = DiskAttached
	disk.UpdatedAt = time.Now().UTC()
	return s.store.SetDisk(disk)
}

// validateDiskAttachment enforces that the disk's placement matches the
// load kind and that neither side is running.
func (s *Supervisor) validateDiskAttachment(disk DiskRecord, loadID string) error {
	driverKind := DriverKind("")
	if load, ok := s.store.catalog.Get(loadID); ok {
		if target, hasHost := load.Hosts[s.host]; hasHost && target.Driver != nil {
			driverKind = target.Driver.Kind
		}
	}
	switch disk.Placement {
	case DiskVM:
		if driverKind != "" && driverKind != DriverVirtualMachine {
			return fmt.Errorf("%w: vm disk requires a virtual-machine load", ErrDiskUnsupported)
		}
	case DiskHost:
		if driverKind != "" && driverKind != DriverProcess {
			return fmt.Errorf("%w: host disk requires a process load", ErrDiskUnsupported)
		}
	case DiskOCI:
		if driverKind != "" && driverKind != DriverOCI {
			return fmt.Errorf("%w: oci disk requires a container load", ErrDiskUnsupported)
		}
	case DiskDrive:
		// A drive-backed disk is a local mount point once mounted, so it can
		// back process, container, or virtual-machine loads. The disk must
		// be mounted first; a bare drive reference is never attached silently.
		if !s.store.driveMountActive(disk.ID) {
			return fmt.Errorf("%w: mount the drive disk before attaching it to a load", ErrDriveNotMounted)
		}
		switch driverKind {
		case DriverProcess, DriverOCI, DriverVirtualMachine, "":
		default:
			return fmt.Errorf("%w: drive disk cannot attach to a %s load", ErrDiskUnsupported, driverKind)
		}
	default:
		return fmt.Errorf("%w: unsupported placement %s", ErrDiskUnsupported, disk.Placement)
	}
	for _, attachment := range disk.Attachments {
		if state, ok := s.store.Get(attachment.LoadID); ok && state.Status == StatusRunning {
			return ErrDiskInUse
		}
	}
	if state, ok := s.store.Get(loadID); ok && state.Status == StatusRunning {
		return ErrDiskInUse
	}
	return nil
}

// DetachDisk removes a vm disk from a load, refusing while it runs.
func (s *Supervisor) DetachDisk(ctx context.Context, id, loadID string) error {
	disk, err := s.store.GetDisk(id)
	if err != nil {
		return err
	}
	if state, ok := s.store.Get(loadID); ok && state.Status == StatusRunning {
		return ErrDiskInUse
	}
	kept := disk.Attachments[:0]
	found := false
	for _, attachment := range disk.Attachments {
		if attachment.LoadID == loadID {
			found = true
			continue
		}
		kept = append(kept, attachment)
	}
	if !found {
		return nil
	}
	disk.Attachments = kept
	disk.Status = DiskReady
	disk.UpdatedAt = time.Now().UTC()
	return s.store.SetDisk(disk)
}

// ResizeDisk grows a vm disk when it is not attached. The selected virtualizer
// Organizer Package owns the native resize semantics.
func (s *Supervisor) ResizeDisk(ctx context.Context, id, newSize string) error {
	if strings.TrimSpace(newSize) == "" {
		return fmt.Errorf("resize size is required")
	}
	disk, err := s.store.GetDisk(id)
	if err != nil {
		return err
	}
	if len(disk.Attachments) > 0 {
		return ErrDiskInUse
	}
	if disk.Placement != DiskVM {
		return fmt.Errorf("%w: only vm disks can be resized", ErrDiskUnsupported)
	}
	if s.virtualizerDiskPackage == nil {
		return fmt.Errorf("%w: virtualizer Organizer Package is not selected", ErrDiskUnsupported)
	}
	if err := s.virtualizerDiskPackage.ResizeDisk(ctx, disk.HostPath, newSize); err != nil {
		return fmt.Errorf("resize disk: %w", err)
	}
	disk.Size = newSize
	disk.UpdatedAt = time.Now().UTC()
	return s.store.SetDisk(disk)
}

// CreateDiskSnapshot snapshots a vm disk (qcow2) with retention pruning.
func (s *Supervisor) CreateDiskSnapshot(ctx context.Context, id, name string, retention int) error {
	record, err := s.store.GetDisk(id)
	if err != nil {
		return err
	}
	if record.Placement != DiskVM || record.Format != "qcow2" {
		return fmt.Errorf("%w: snapshots require a vm (qcow2) disk", ErrDiskUnsupported)
	}
	if retention == 0 && record.SnapshotRetention > 0 {
		retention = record.SnapshotRetention
	}
	if s.virtualizerDiskPackage == nil {
		return fmt.Errorf("%w: virtualizer Organizer Package is not selected", ErrDiskUnsupported)
	}
	return s.virtualizerDiskPackage.CreateSnapshot(ctx, record.HostPath, name, retention)
}

func (s *Supervisor) ListDiskSnapshots(ctx context.Context, id string) ([]string, error) {
	record, err := s.store.GetDisk(id)
	if err != nil {
		return nil, err
	}
	if record.Placement != DiskVM || record.Format != "qcow2" {
		return nil, fmt.Errorf("%w: snapshots require a vm (qcow2) disk", ErrDiskUnsupported)
	}
	if s.virtualizerDiskPackage == nil {
		return nil, fmt.Errorf("%w: virtualizer Organizer Package is not selected", ErrDiskUnsupported)
	}
	return s.virtualizerDiskPackage.ListSnapshots(ctx, record.HostPath)
}

// RestoreDiskSnapshot applies a snapshot, refusing while attached.
func (s *Supervisor) RestoreDiskSnapshot(ctx context.Context, id, name string) error {
	if s.store.diskAttached(id) {
		return ErrDiskInUse
	}
	record, err := s.store.GetDisk(id)
	if err != nil {
		return err
	}
	if record.Placement != DiskVM || record.Format != "qcow2" {
		return fmt.Errorf("%w: snapshots require a vm (qcow2) disk", ErrDiskUnsupported)
	}
	if s.virtualizerDiskPackage == nil {
		return fmt.Errorf("%w: virtualizer Organizer Package is not selected", ErrDiskUnsupported)
	}
	return s.virtualizerDiskPackage.RestoreSnapshot(ctx, record.HostPath, name)
}
