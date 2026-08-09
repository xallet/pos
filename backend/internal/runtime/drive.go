package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrDriveNotFound = errors.New("drive not found")
	ErrDriveInUse    = errors.New("drive is in use by a disk")
)

type DriveStatus string

const (
	DriveLinked DriveStatus = "linked"
	DriveError  DriveStatus = "error"
)

// Drive is an entity account-layer resource representing a linked storage
// provider account (Google Drive, Dropbox, Box, S3, OneDrive, ...). A drive can
// be picked as the backing for a Disk that packages, containers, or virtualisers
// mount -- the NetDrive capability.
type DriveRecord struct {
	ID                string      `json:"id"`
	EntityID          string      `json:"entityId,omitempty"`
	Provider          string      `json:"provider"`
	ProviderAccountID string      `json:"providerAccountId,omitempty"`
	Name              string      `json:"name"`
	RootFolder        string      `json:"rootFolder,omitempty"`
	SecretRef         string      `json:"secretRef,omitempty"`
	Capabilities      []string    `json:"capabilities,omitempty"`
	CapacityBytes     int64       `json:"capacityBytes,omitempty"`
	UsedBytes         int64       `json:"usedBytes,omitempty"`
	UsageAvailable    bool        `json:"usageAvailable,omitempty"`
	Status            DriveStatus `json:"status"`
	LastError         string      `json:"lastError,omitempty"`
	CreatedAt         time.Time   `json:"createdAt"`
	UpdatedAt         time.Time   `json:"updatedAt"`
}

// DriveCapabilities are the capability strings a provider-backed drive claims.
const (
	DriveCapReadWrite = "read-write"
	DriveCapReadOnly  = "read-only"
	DriveCapSnapshot  = "snapshot"
	DriveCapResize    = "resize"
)

func cloneDrive(record DriveRecord) DriveRecord {
	record.Capabilities = append([]string(nil), record.Capabilities...)
	return record
}

// CreateDrive registers a storage provider account as a managed drive.
func (s *Supervisor) CreateDrive(ctx context.Context, provider, name, rootFolder, secretRef string, capabilities []string) (DriveRecord, error) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return DriveRecord{}, fmt.Errorf("drive provider is required")
	}
	if strings.TrimSpace(name) == "" {
		name = provider
	}
	record := DriveRecord{
		ID:           uuid.NewString(),
		Provider:     provider,
		Name:         name,
		RootFolder:   strings.TrimSpace(rootFolder),
		SecretRef:    strings.TrimSpace(secretRef),
		Capabilities: append([]string(nil), capabilities...),
		Status:       DriveLinked,
		CreatedAt:    time.Now().UTC(),
	}
	if len(record.Capabilities) == 0 {
		record.Capabilities = []string{DriveCapReadWrite}
	}
	if err := s.store.SetDrive(record); err != nil {
		return DriveRecord{}, err
	}
	return cloneDrive(record), nil
}

func (s *Supervisor) GetDrive(id string) (DriveRecord, error) {
	return s.store.GetDrive(id)
}

func (s *Supervisor) ListDrives() []DriveRecord {
	return s.store.ListDrives()
}

// DeleteDrive removes a drive that no disk references.
func (s *Supervisor) DeleteDrive(ctx context.Context, id string) error {
	if s.store.driveInUse(id) {
		return ErrDriveInUse
	}
	return s.store.RemoveDrive(id)
}

// CreateDiskFromDrive picks a drive as the backing for a managed disk. The disk
// is linked now; mounting it for a workload requires the drive mount adapter.
func (s *Supervisor) CreateDiskFromDrive(ctx context.Context, name, driveID string) (DiskRecord, error) {
	drive, err := s.store.GetDrive(driveID)
	if err != nil {
		return DiskRecord{}, err
	}
	if drive.Status != DriveLinked {
		return DiskRecord{}, fmt.Errorf("drive %s is not linked", driveID)
	}
	record := DiskRecord{
		ID:        uuid.NewString(),
		Name:      strings.TrimSpace(name),
		Format:    "drive",
		Placement: DiskDrive,
		Source:    "drive:" + driveID,
		DriveID:   driveID,
		Status:    DiskReady,
		HostPath:  diskBaseDir(s.root, uuid.NewString()),
		CreatedAt: time.Now().UTC(),
	}
	if record.Name == "" {
		record.Name = drive.Name + "-drive"
	}
	if err := s.store.SetDisk(record); err != nil {
		return DiskRecord{}, err
	}
	return cloneDisk(record), nil
}

// DriveDiskMountCommand synthesizes the operator-facing mount command for a
// drive-backed disk so it can be surfaced without Xallet owning FUSE daemons.
// Providers go through a generic rclone-style driver and may be overridden per
// provider in later milestones.
func (s *Supervisor) DriveDiskMountCommand(diskID string) (string, error) {
	disk, err := s.store.GetDisk(diskID)
	if err != nil {
		return "", err
	}
	if disk.Placement != DiskDrive {
		return "", fmt.Errorf("%w: not a drive-backed disk", ErrDiskUnsupported)
	}
	drive, err := s.store.GetDrive(disk.DriveID)
	if err != nil {
		return "", err
	}
	remote := drive.Provider
	if drive.RootFolder != "" {
		remote += ":" + drive.RootFolder
	}
	return fmt.Sprintf("rclone mount %s %s", remote, disk.HostPath), nil
}

// --- store -----------------------------------------------------------------

func (s *Store) SetDrive(record DriveRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drives == nil {
		s.drives = map[string]DriveRecord{}
	}
	record.UpdatedAt = time.Now().UTC()
	s.drives[record.ID] = cloneDrive(record)
	return s.persistLocked()
}

func (s *Store) GetDrive(id string) (DriveRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.drives[id]
	if !ok {
		return DriveRecord{}, ErrDriveNotFound
	}
	return cloneDrive(record), nil
}

func (s *Store) ListDrives() []DriveRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	drives := make([]DriveRecord, 0, len(s.drives))
	for _, record := range s.drives {
		drives = append(drives, cloneDrive(record))
	}
	sort.Slice(drives, func(i, j int) bool { return drives[i].ID < drives[j].ID })
	return drives
}

func (s *Store) RemoveDrive(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.drives[id]; !ok {
		return ErrDriveNotFound
	}
	delete(s.drives, id)
	return s.persistLocked()
}

// driveInUse reports whether any disk references the drive as its backing.
func (s *Store) driveInUse(driveID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, disk := range s.disks {
		if disk.DriveID == driveID {
			return true
		}
	}
	return false
}
