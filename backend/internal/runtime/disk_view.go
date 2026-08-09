package runtime

import "strings"

// mergedEnvironmentOverrides returns a new map of base overlaid by overrides,
// leaving both inputs untouched.
func mergedEnvironmentOverrides(base, overrides map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(overrides))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range overrides {
		out[key] = value
	}
	return out
}

// diskEnvironmentForWorkload returns environment overrides injected into a
// workload from its attached disks: XALLET_DISK_<NAME> -> host path. Disk env
// wins over the driver's own environment.
func (s *Supervisor) diskEnvironmentForWorkload(workloadID string) map[string]string {
	overrides := map[string]string{}
	for _, disk := range s.store.ListDisks() {
		for _, attachment := range disk.Attachments {
			if attachment.WorkloadID != workloadID {
				continue
			}
			key := diskEnvironmentKey(disk.Name)
			overrides[key] = disk.HostPath
		}
	}
	return overrides
}

// diskVolumesForWorkload returns bind-mount volumes for attached oci disks so a
// container mounts the disk's backing directory at its attachment target.
// Drive-backed disks surface their mounted host path the same way for container
// workloads.
func (s *Supervisor) diskVolumesForWorkload(workloadID string) []VolumeSpec {
	volumes := []VolumeSpec{}
	for _, disk := range s.store.ListDisks() {
		for _, attachment := range disk.Attachments {
			if attachment.WorkloadID != workloadID {
				continue
			}
			switch disk.Placement {
			case DiskOCI, DiskDrive:
				volumes = append(volumes, VolumeSpec{
					Source: disk.HostPath,
					Target: attachment.Target,
				})
			}
		}
	}
	return volumes
}

// diskEnvironmentKey sanitizes a disk name into an upper-snake env var name.
func diskEnvironmentKey(name string) string {
	sanitized := strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		default:
			return '_'
		}
	}, name)
	return "XALLET_DISK_" + strings.ToUpper(strings.Trim(sanitized, "_"))
}

// ListDiskViews returns all managed disks plus read-only projections of the
// workloads and application volumes that already own storage, so the whole
// host's disks are observable through the unified Disk control plane without
// disturbing the mature ApplicationVolume/VM-supervision paths.
func (s *Supervisor) ListDiskViews() []DiskRecord {
	byID := make(map[string]DiskRecord, 16)
	for _, disk := range s.store.ListDisks() {
		byID[disk.ID] = disk
	}
	for _, view := range s.vmWorkloadDiskViews() {
		byID[view.ID] = view
	}
	for _, view := range s.applicationVolumeViews() {
		byID[view.ID] = view
	}
	disks := make([]DiskRecord, 0, len(byID))
	for _, disk := range byID {
		disks = append(disks, disk)
	}
	sortDisksByID(disks)
	return disks
}

// GetDiskView resolves a managed disk first, then a projected workload or
// application-volume view, so the read-only views are reachable by id.
func (s *Supervisor) GetDiskView(id string) (DiskRecord, error) {
	if disk, err := s.store.GetDisk(id); err == nil {
		return disk, nil
	}
	for _, view := range s.vmWorkloadDiskViews() {
		if view.ID == id {
			return view, nil
		}
	}
	for _, view := range s.applicationVolumeViews() {
		if view.ID == id {
			return view, nil
		}
	}
	return DiskRecord{}, ErrDiskNotFound
}

// vmWorkloadDiskViews projects the declared disk of each supervised
// virtual-machine workload into a Disk record, sourced from the catalog driver
// so an unstarted VM's disk is still observable.
func (s *Supervisor) vmWorkloadDiskViews() []DiskRecord {
	views := []DiskRecord{}
	for _, workload := range s.store.catalog.List() {
		target, ok := workload.Hosts[s.host]
		if !ok || target.Driver == nil || target.Driver.Kind != DriverVirtualMachine || target.Driver.Disk == "" {
			continue
		}
		driver := target.Driver
		hostPath := vmDiskPath(s.root, workload.ID)
		status := DiskReady
		attachments := []DiskAttachment{}
		if state, ok := s.store.Get(workload.ID); ok {
			if state.Status == StatusRunning || state.Status == StatusStarting {
				status = DiskAttached
				attachments = []DiskAttachment{{
					WorkloadID: workload.ID,
					Placement:  string(DiskVM),
					AttachedAt: state.UpdatedAt,
				}}
			}
			if state.VirtualMachine != nil && state.VirtualMachine.Disk != "" {
				hostPath = state.VirtualMachine.Disk
			}
		}
		views = append(views, DiskRecord{
			ID:          "vm-disk-" + workload.ID,
			Name:        workload.ServiceID + "-vm-disk",
			Size:        driver.Disk,
			Format:      vmDiskFormat(driver.Hypervisor),
			Placement:   DiskVM,
			Source:      "workload",
			Status:      status,
			HostPath:    hostPath,
			Attachments: attachments,
		})
	}
	return views
}

// applicationVolumeViews projects managed application volumes into Disk records.
func (s *Supervisor) applicationVolumeViews() []DiskRecord {
	records := s.store.ListApplicationVolumes()
	views := make([]DiskRecord, 0, len(records))
	for _, record := range records {
		placement := DiskHost
		if record.Driver == "engine-local" {
			placement = DiskOCI
		}
		attachments := make([]DiskAttachment, 0, len(record.Attachments))
		for _, attachment := range record.Attachments {
			attachments = append(attachments, DiskAttachment{
				WorkloadID: attachment.InstanceID,
				Placement:  string(record.EngineID),
				Target:     attachment.Target,
				ReadOnly:   attachment.ReadOnly,
				AttachedAt: attachment.AttachedAt,
			})
		}
		views = append(views, DiskRecord{
			ID:          record.ID,
			Name:        record.ManifestID,
			Format:      "application",
			Placement:   placement,
			Source:      "workload",
			Status:      DiskStatus(record.Status),
			HostPath:    record.HostPath,
			Attachments: attachments,
			CreatedAt:   record.CreatedAt,
			UpdatedAt:   record.UpdatedAt,
		})
	}
	return views
}

func sortDisksByID(disks []DiskRecord) {
	for i := 1; i < len(disks); i++ {
		for j := i; j > 0 && disks[j].ID < disks[j-1].ID; j-- {
			disks[j], disks[j-1] = disks[j-1], disks[j]
		}
	}
}
