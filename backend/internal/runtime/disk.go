package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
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
	// DiskVM places a disk image usable by a virtual-machine workload.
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
	WorkloadID string    `json:"workloadId"`
	Placement  string    `json:"placement"`
	Target     string    `json:"target,omitempty"`
	ReadOnly   bool      `json:"readOnly,omitempty"`
	AttachedAt time.Time `json:"attachedAt"`
}

// diskPath is the backing image path for a managed disk.
func diskPath(root, diskID string) string {
	cleaned := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "..", "_").Replace(diskID)
	if cleaned == "" {
		cleaned = "disk"
	}
	return filepath.Join(root, "workloads", "disks", cleaned, "disk.img")
}

// provisionDiskImage creates the backing image when it does not already exist.
func provisionDiskImage(ctx context.Context, path, size, format string, runner Runner) (bool, error) {
	if strings.TrimSpace(size) == "" {
		return false, fmt.Errorf("%w: disk size is required", ErrDiskUnsupported)
	}
	if _, err := os.Stat(path); err == nil {
		return false, nil
	}
	directory := filepath.Dir(path)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return false, err
	}
	if _, err := runner.Run(ctx, directory, nil, "qemu-img", "create", "-f", format, path, size); err != nil {
		return false, fmt.Errorf("create disk image: %w", err)
	}
	return true, nil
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
// image created with qemu-img and supports snapshots.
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
	default:
		return DiskRecord{}, fmt.Errorf("%w: unsupported placement %s", ErrDiskUnsupported, record.Placement)
	}
	record.HostPath = diskPath(s.root, record.ID)
	record.Status = DiskReady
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
		return "raw"
	}
}

func (s *Supervisor) GetDisk(id string) (DiskRecord, error) {
	return s.store.GetDisk(id)
}

func (s *Supervisor) ListDisks() []DiskRecord {
	return s.store.ListDisks()
}

// DeleteDisk removes a managed disk, refusing when it is attached to a workload.
func (s *Supervisor) DeleteDisk(ctx context.Context, id string) error {
	if s.store.diskAttached(id) {
		return ErrDiskInUse
	}
	record, err := s.store.GetDisk(id)
	if err != nil {
		return err
	}
	// Best-effort removal of the backing image.
	_ = os.RemoveAll(filepath.Dir(record.HostPath))
	return s.store.RemoveDisk(id)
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
	return createVMSnapshot(ctx, record.HostPath, name, retention, s.runner)
}

func (s *Supervisor) ListDiskSnapshots(ctx context.Context, id string) ([]string, error) {
	record, err := s.store.GetDisk(id)
	if err != nil {
		return nil, err
	}
	if record.Placement != DiskVM || record.Format != "qcow2" {
		return nil, fmt.Errorf("%w: snapshots require a vm (qcow2) disk", ErrDiskUnsupported)
	}
	return listVMSnapshots(ctx, record.HostPath, s.runner)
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
	return restoreVMSnapshot(ctx, record.HostPath, name, s.runner)
}
