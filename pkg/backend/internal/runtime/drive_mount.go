package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
)

var (
	ErrDriveMountNotFound    = errors.New("drive mount not found")
	ErrDriveMountActive      = errors.New("drive mount is already active")
	ErrDriveNotMounted       = errors.New("drive disk is not mounted")
	ErrDriveMountUnsupported = errors.New("drive mount unsupported for this provider")
)

// DriveMountStatus reflects the lifecycle of a drive-backed disk's mount point.
type DriveMountStatus string

const (
	DriveMountPlanned   DriveMountStatus = "planned"
	DriveMountMounted   DriveMountStatus = "mounted"
	DriveMountFailed    DriveMountStatus = "failed"
	DriveMountUnmounted DriveMountStatus = "unmounted"
)

// DriveMountRecord tracks a live mount of a drive-backed disk. The mount adapter
// turns a drive reference (provider + root folder + secret) into a local mount
// point at the disk's host path; the mount must be granted and audited like any
// other provider-bearing attachment.
type DriveMountRecord struct {
	DiskID      string           `json:"diskId"`
	DriveID     string           `json:"driveId"`
	MountPoint  string           `json:"mountPoint"`
	Remote      string           `json:"remote,omitempty"`
	Adapter     string           `json:"adapter"`
	Status      DriveMountStatus `json:"status"`
	GrantID     string           `json:"grantId,omitempty"`
	PID         int              `json:"pid,omitempty"`
	Identity    string           `json:"identity,omitempty"`
	LastError   string           `json:"lastError,omitempty"`
	CreatedAt   time.Time        `json:"createdAt"`
	MountedAt   time.Time        `json:"mountedAt,omitempty"`
	UnmountedAt time.Time        `json:"unmountedAt,omitempty"`
}

func cloneDriveMount(record DriveMountRecord) DriveMountRecord {
	return record
}

// --- store -----------------------------------------------------------------

func (s *Store) SetDriveMount(record DriveMountRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.driveMounts == nil {
		s.driveMounts = map[string]DriveMountRecord{}
	}
	s.driveMounts[record.DiskID] = cloneDriveMount(record)
	return s.persistLocked()
}

func (s *Store) GetDriveMount(diskID string) (DriveMountRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.driveMounts[diskID]
	if !ok {
		return DriveMountRecord{}, ErrDriveMountNotFound
	}
	return cloneDriveMount(record), nil
}

func (s *Store) ListDriveMounts() []DriveMountRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	records := make([]DriveMountRecord, 0, len(s.driveMounts))
	for _, record := range s.driveMounts {
		records = append(records, cloneDriveMount(record))
	}
	sort.Slice(records, func(i, j int) bool { return records[i].DiskID < records[j].DiskID })
	return records
}

func (s *Store) RemoveDriveMount(diskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.driveMounts[diskID]; !ok {
		return ErrDriveMountNotFound
	}
	delete(s.driveMounts, diskID)
	return s.persistLocked()
}

func (s *Store) driveMountActive(diskID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.driveMounts[diskID]
	return ok && record.Status == DriveMountMounted
}

// DriveMountSpec describes a drive-backed disk being mounted or unmounted.
type DriveMountSpec struct {
	DiskID     string
	Drive      DriveRecord
	MountPoint string
	Remote     string
}

// DriveMountAdapter is the pluggable adapter that mounts a drive reference at a
// local mount point. Adapters must return binary + argument vectors (never a raw
// shell string) so provider values are never interpreted by a shell.
type DriveMountAdapter interface {
	// AdapterName identifies the adapter in the mount record.
	AdapterName() string
	// Available reports whether the adapter can mount on this host.
	Available() bool
	// MountCommand returns the argv of the supervised mount command.
	MountCommand(ctx context.Context, spec DriveMountSpec) ([]string, error)
	// UnmountCommand returns the argv that tears the mount down (no-op when
	// stopping the supervised process already releases the mount).
	UnmountCommand(ctx context.Context, spec DriveMountSpec) ([]string, error)
}

// defaultDriveMountAdapter is the rclone/WebDAV-style generic driver and the
// deploy-command fallback for any provider without a more specific adapter.
type defaultDriveMountAdapter struct{}

func (defaultDriveMountAdapter) AdapterName() string { return "rclone" }

func (defaultDriveMountAdapter) Available() bool { return true }

func (defaultDriveMountAdapter) MountCommand(_ context.Context, spec DriveMountSpec) ([]string, error) {
	if strings.TrimSpace(spec.Remote) == "" {
		return nil, fmt.Errorf("%w: remote is required", ErrDriveMountUnsupported)
	}
	return []string{"rclone", "mount", spec.Remote, spec.MountPoint, "--vfs-cache-mode", "off"}, nil
}

func (defaultDriveMountAdapter) UnmountCommand(_ context.Context, spec DriveMountSpec) ([]string, error) {
	return []string{"fusermount", "-u", spec.MountPoint}, nil
}

// driveRemote builds the rclone-style remote for a drive record.
func driveRemote(drive DriveRecord) string {
	remote := drive.Provider
	if drive.RootFolder != "" {
		remote += ":" + drive.RootFolder
	}
	return remote
}

// MountDriveDisk activates the drive-backed disk's mount point through the drive
// mount adapter. The mount is refused when another mount is already active and
// is recorded with the grant that authorized it.
func (s *Supervisor) MountDriveDisk(ctx context.Context, diskID, grantID string) (DriveMountRecord, error) {
	disk, err := s.store.GetDisk(diskID)
	if err != nil {
		return DriveMountRecord{}, err
	}
	if disk.Placement != DiskDrive {
		return DriveMountRecord{}, fmt.Errorf("%w: disk %s is not drive-backed", ErrDiskUnsupported, diskID)
	}
	if s.store.driveMountActive(diskID) {
		return DriveMountRecord{}, ErrDriveMountActive
	}
	drive, err := s.store.GetDrive(disk.DriveID)
	if err != nil {
		return DriveMountRecord{}, err
	}
	if drive.Status != DriveLinked {
		return DriveMountRecord{}, fmt.Errorf("drive %s is not linked", disk.DriveID)
	}
	adapter := defaultDriveMountAdapter{}
	if !adapter.Available() {
		return DriveMountRecord{}, fmt.Errorf("%w: adapter %s not available", ErrDriveMountUnsupported, adapter.AdapterName())
	}
	spec := DriveMountSpec{
		DiskID:     disk.ID,
		Drive:      drive,
		MountPoint: disk.HostPath,
		Remote:     driveRemote(drive),
	}
	s.reconcileMu.Lock()
	packageAdapter := s.driveMountPackage
	allowFallback := s.allowDriveMountFallback.Load()
	nodeID := ""
	s.reconcileMu.Unlock()
	if packageAdapter != nil {
		identity, identityErr := s.store.LocalIdentity()
		if identityErr != nil {
			return DriveMountRecord{}, identityErr
		}
		nodeID = identity.NodeID
		response, invokeErr := packageAdapter.Mount(ctx, nodeID, spec, grantID)
		if invokeErr != nil {
			return DriveMountRecord{}, invokeErr
		}
		record := DriveMountRecord{
			DiskID: disk.ID, DriveID: drive.ID, MountPoint: disk.HostPath,
			Remote: response.Remote, Adapter: response.Adapter, Status: DriveMountMounted,
			GrantID: strings.TrimSpace(grantID), PID: response.PID, Identity: response.Identity,
			CreatedAt: time.Now().UTC(), MountedAt: time.Now().UTC(),
		}
		if record.Remote == "" {
			record.Remote = spec.Remote
		}
		if record.Adapter == "" {
			record.Adapter = "Package"
		}
		if err := s.store.SetDriveMount(record); err != nil {
			return record, err
		}
		s.auditDriveMount("DRIVE_MOUNTED", record, map[string]any{
			"adapter": record.Adapter, "remote": record.Remote, "grantId": record.GrantID,
		})
		return record, nil
	}
	if !allowFallback {
		return DriveMountRecord{}, fmt.Errorf("drive mount Organizer Package is not provided by the active composition")
	}
	argv, err := adapter.MountCommand(ctx, spec)
	if err != nil {
		return DriveMountRecord{}, err
	}
	return s.startDriveMount(ctx, adapter, spec, argv, grantID)
}

func (s *Supervisor) startDriveMount(
	ctx context.Context,
	adapter DriveMountAdapter,
	spec DriveMountSpec,
	argv []string,
	grantID string,
) (DriveMountRecord, error) {
	if err := os.MkdirAll(spec.MountPoint, 0o700); err != nil {
		return DriveMountRecord{}, fmt.Errorf("create drive mount point: %w", err)
	}
	record := DriveMountRecord{
		DiskID:     spec.DiskID,
		DriveID:    spec.Drive.ID,
		MountPoint: spec.MountPoint,
		Remote:     spec.Remote,
		Adapter:    adapter.AdapterName(),
		Status:     DriveMountPlanned,
		GrantID:    strings.TrimSpace(grantID),
		CreatedAt:  time.Now().UTC(),
	}
	process, err := s.processManager.Start(ManagedProcessSpec{
		Directory:   spec.MountPoint,
		Command:     argv[0],
		Args:        append([]string(nil), argv[1:]...),
		Environment: map[string]string{"RCLONE_VERBOSE": "0"},
		Stdout:      io.Discard,
		Stderr:      io.Discard,
	})
	if err != nil {
		record.Status = DriveMountFailed
		record.LastError = err.Error()
		_ = s.store.SetDriveMount(record)
		return record, fmt.Errorf("start drive mount: %w", err)
	}
	s.driveMountMu.Lock()
	s.driveMounts[spec.DiskID] = process
	s.driveMountMu.Unlock()

	record.PID = process.PID()
	record.Identity = process.Identity()
	record.Status = DriveMountMounted
	record.MountedAt = time.Now().UTC()
	if err := s.store.SetDriveMount(record); err != nil {
		return record, err
	}
	s.auditDriveMount("DRIVE_MOUNTED", record, map[string]any{
		"adapter": record.Adapter, "remote": record.Remote, "grantId": record.GrantID,
	})
	go s.monitorDriveMount(record, process)
	return record, nil
}

func (s *Supervisor) UnmountDriveDisk(ctx context.Context, diskID string) (DriveMountRecord, error) {
	record, err := s.store.GetDriveMount(diskID)
	if err != nil {
		return DriveMountRecord{}, err
	}
	if record.Status != DriveMountMounted {
		return DriveMountRecord{}, fmt.Errorf("%w: disk %s is not mounted", ErrDriveNotMounted, diskID)
	}
	if disk, diskErr := s.store.GetDisk(diskID); diskErr == nil {
		if drive, driveErr := s.store.GetDrive(disk.DriveID); driveErr == nil {
			s.reconcileMu.Lock()
			packageAdapter := s.driveMountPackage
			allowFallback := s.allowDriveMountFallback.Load()
			s.reconcileMu.Unlock()
			if packageAdapter != nil {
				identity, identityErr := s.store.LocalIdentity()
				if identityErr != nil {
					return DriveMountRecord{}, identityErr
				}
				spec := DriveMountSpec{DiskID: disk.ID, Drive: drive, MountPoint: record.MountPoint, Remote: record.Remote}
				if _, invokeErr := packageAdapter.Unmount(ctx, identity.NodeID, spec, record.GrantID); invokeErr != nil {
					return DriveMountRecord{}, invokeErr
				}
				record.Status = DriveMountUnmounted
				record.UnmountedAt = time.Now().UTC()
				if err := s.store.SetDriveMount(record); err != nil {
					return record, err
				}
				s.auditDriveMount("DRIVE_UNMOUNTED", record, map[string]any{
					"adapter": record.Adapter, "remote": record.Remote,
				})
				return record, nil
			}
			if !allowFallback {
				return DriveMountRecord{}, fmt.Errorf("drive mount Organizer Package is not provided by the active composition")
			}
			if process := s.lookupDriveMount(diskID); process != nil && process.Alive() {
				stopCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				_ = process.Stop(stopCtx, 10*time.Second)
				cancel()
			}
			s.removeDriveMount(diskID)
			spec := DriveMountSpec{
				DiskID: disk.ID, Drive: drive, MountPoint: record.MountPoint, Remote: record.Remote,
			}
			if argv, cmdErr := (defaultDriveMountAdapter{}).UnmountCommand(ctx, spec); cmdErr == nil {
				_, _ = s.runner.Run(ctx, spec.MountPoint, nil, argv[0], argv[1:]...)
			}
		}
	}
	record.Status = DriveMountUnmounted
	record.UnmountedAt = time.Now().UTC()
	if err := s.store.SetDriveMount(record); err != nil {
		return record, err
	}
	s.auditDriveMount("DRIVE_UNMOUNTED", record, map[string]any{
		"adapter": record.Adapter, "remote": record.Remote,
	})
	return record, nil
}

func (s *Supervisor) monitorDriveMount(record DriveMountRecord, process ManagedProcess) {
	_ = process.Wait()
	s.removeDriveMount(record.DiskID)
	current, err := s.store.GetDriveMount(record.DiskID)
	if err != nil || current.Status != DriveMountMounted {
		return
	}
	current.Status = DriveMountUnmounted
	current.UnmountedAt = time.Now().UTC()
	current.LastError = "drive mount process exited"
	_ = s.store.SetDriveMount(current)
}

func (s *Supervisor) lookupDriveMount(diskID string) ManagedProcess {
	s.driveMountMu.Lock()
	process := s.driveMounts[diskID]
	s.driveMountMu.Unlock()
	if process != nil {
		return process
	}
	record, err := s.store.GetDriveMount(diskID)
	if err != nil || record.PID <= 0 || record.Identity == "" {
		return nil
	}
	process, err = s.processManager.Find(record.PID, record.Identity)
	if err != nil {
		return nil
	}
	s.driveMountMu.Lock()
	s.driveMounts[diskID] = process
	s.driveMountMu.Unlock()
	return process
}

func (s *Supervisor) removeDriveMount(diskID string) {
	s.driveMountMu.Lock()
	delete(s.driveMounts, diskID)
	s.driveMountMu.Unlock()
}

// auditDriveMount records mount events on the control plane when one exists.
func (s *Supervisor) auditDriveMount(kind string, record DriveMountRecord, details map[string]any) {
	control := s.store.ControlPlane()
	if control == nil {
		return
	}
	entity, err := control.GetEntity()
	if err != nil {
		return
	}
	if details == nil {
		details = map[string]any{}
	}
	details["diskId"] = record.DiskID
	details["driveId"] = record.DriveID
	control.audit(entity.ID, kind, record.DiskID, details)
}

// DriveMountView is the operator-facing projection of a drive mount.
type DriveMountView struct {
	DriveMountRecord
}

func (s *Supervisor) ListDriveMountViews() []DriveMountRecord {
	return s.store.ListDriveMounts()
}

func (s *Supervisor) GetDriveMountView(diskID string) (DriveMountRecord, error) {
	return s.store.GetDriveMount(diskID)
}
