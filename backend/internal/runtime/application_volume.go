package runtime

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrApplicationVolumeNotFound = errors.New("application volume not found")
	ErrApplicationVolumeInUse    = errors.New("application volume is in use")
)

type ApplicationVolumeStatus string

const (
	ApplicationVolumePlanned  ApplicationVolumeStatus = "planned"
	ApplicationVolumeReady    ApplicationVolumeStatus = "ready"
	ApplicationVolumeAttached ApplicationVolumeStatus = "attached"
	ApplicationVolumeReleased ApplicationVolumeStatus = "released"
	ApplicationVolumeFailed   ApplicationVolumeStatus = "failed"
)

type ApplicationVolumeRecord struct {
	ID            string                        `json:"id"`
	ApplicationID string                        `json:"applicationId"`
	ManifestID    string                        `json:"manifestId"`
	Driver        string                        `json:"driver"`
	Scope         string                        `json:"scope"`
	Access        string                        `json:"access"`
	Lifecycle     string                        `json:"lifecycle"`
	Status        ApplicationVolumeStatus       `json:"status"`
	HostPath      string                        `json:"hostPath,omitempty"`
	EngineID      EngineID                      `json:"engineId,omitempty"`
	EngineName    string                        `json:"engineName,omitempty"`
	Attachments   []ApplicationVolumeAttachment `json:"attachments"`
	LastError     string                        `json:"lastError,omitempty"`
	CreatedAt     time.Time                     `json:"createdAt"`
	UpdatedAt     time.Time                     `json:"updatedAt"`
}

type ApplicationVolumeAttachment struct {
	InstanceID string    `json:"instanceId"`
	ServiceID  string    `json:"serviceId"`
	EngineID   EngineID  `json:"engineId"`
	Target     string    `json:"target"`
	ReadOnly   bool      `json:"readOnly,omitempty"`
	AttachedAt time.Time `json:"attachedAt"`
}

type ApplicationVolumeView struct {
	ApplicationVolumeRecord
	UsageBytes     int64 `json:"usageBytes"`
	UsageAvailable bool  `json:"usageAvailable"`
}

func normalizeApplicationVolumeSpec(spec ApplicationVolumeSpec) ApplicationVolumeSpec {
	if spec.Driver == "" {
		spec.Driver = "xallet-local"
	}
	if spec.Scope == "" {
		if spec.Driver == "engine-local" {
			spec.Scope = "engine"
		} else {
			spec.Scope = "host"
		}
	}
	if spec.Access == "" {
		spec.Access = "single-writer"
	}
	if spec.Lifecycle == "" {
		spec.Lifecycle = "retain"
	}
	return spec
}

func validateApplicationVolumeSpecs(spec ApplicationSpec) error {
	for manifestID, raw := range spec.Volumes {
		if !applicationNamePattern.MatchString(manifestID) {
			return fmt.Errorf("volume %s has an invalid id", manifestID)
		}
		volume := normalizeApplicationVolumeSpec(raw)
		switch volume.Driver {
		case "xallet-local", "engine-local":
		default:
			return fmt.Errorf("volume %s driver must be xallet-local or engine-local", manifestID)
		}
		switch volume.Scope {
		case "host", "engine":
		default:
			return fmt.Errorf("volume %s scope must be host or engine", manifestID)
		}
		if volume.Driver == "xallet-local" && volume.Scope != "host" {
			return fmt.Errorf("volume %s using xallet-local must have host scope", manifestID)
		}
		if volume.Driver == "engine-local" && volume.Scope != "engine" {
			return fmt.Errorf("volume %s using engine-local must have engine scope", manifestID)
		}
		switch volume.Access {
		case "single-writer", "shared", "read-only-many":
		default:
			return fmt.Errorf("volume %s access must be single-writer, shared, or read-only-many", manifestID)
		}
		if volume.Lifecycle != "retain" && volume.Lifecycle != "application" {
			return fmt.Errorf("volume %s lifecycle must be retain or application", manifestID)
		}
	}
	return nil
}

func planApplicationVolumes(spec ApplicationSpec, services []PlannedService) ([]PlannedVolume, error) {
	byService := make(map[string]PlannedService, len(services))
	for _, service := range services {
		byService[service.ServiceID] = service
	}
	ids := make([]string, 0, len(spec.Volumes))
	for id := range spec.Volumes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	planned := make([]PlannedVolume, 0, len(ids))
	for _, id := range ids {
		volumeSpec := normalizeApplicationVolumeSpec(spec.Volumes[id])
		volume := PlannedVolume{
			ID: id, Driver: volumeSpec.Driver, Scope: volumeSpec.Scope,
			Access: volumeSpec.Access, Lifecycle: volumeSpec.Lifecycle,
		}
		writableInstances := 0
		engines := map[EngineID]bool{}
		for _, serviceID := range sortedServiceIDs(spec.Services) {
			servicePlan := byService[serviceID]
			for _, mount := range spec.Services[serviceID].Mounts {
				if mount.Volume != id {
					continue
				}
				volume.Mounts = append(volume.Mounts, PlannedVolumeMount{
					ServiceID: serviceID, EngineID: servicePlan.EngineID, Target: mount.Target,
					ReadOnly: mount.ReadOnly, Replicas: servicePlan.Replicas,
				})
				engines[servicePlan.EngineID] = true
				if !mount.ReadOnly {
					writableInstances += servicePlan.Replicas
				}
				if volume.Access == "read-only-many" && !mount.ReadOnly {
					return nil, fmt.Errorf("volume %s uses read-only-many access but service %s requests a writable mount", id, serviceID)
				}
			}
		}
		if volume.Access == "single-writer" && writableInstances > 1 {
			return nil, fmt.Errorf("volume %s uses single-writer access but is writable from %d service instances", id, writableInstances)
		}
		if volume.Scope == "engine" && len(engines) > 1 {
			return nil, fmt.Errorf("volume %s is engine-local but its mounts span multiple engines; use driver xallet-local for same-host cross-engine storage", id)
		}
		planned = append(planned, volume)
	}
	return planned, nil
}

func reconcileApplicationVolumeRecords(
	applicationID string,
	existing []ApplicationVolumeRecord,
	plan []PlannedVolume,
	now time.Time,
) []ApplicationVolumeRecord {
	byManifestID := make(map[string]ApplicationVolumeRecord, len(existing))
	for _, record := range existing {
		byManifestID[record.ManifestID] = record
	}
	result := make([]ApplicationVolumeRecord, 0, len(plan))
	for _, planned := range plan {
		record, ok := byManifestID[planned.ID]
		if !ok {
			record = ApplicationVolumeRecord{
				ID: uuid.NewString(), ApplicationID: applicationID, ManifestID: planned.ID,
				Status: ApplicationVolumePlanned, Attachments: []ApplicationVolumeAttachment{}, CreatedAt: now,
			}
		}
		record.ApplicationID = applicationID
		record.ManifestID = planned.ID
		record.Driver = planned.Driver
		record.Scope = planned.Scope
		record.Access = planned.Access
		record.Lifecycle = planned.Lifecycle
		record.UpdatedAt = now
		result = append(result, record)
	}
	return result
}

func validateApplicationVolumeUpdate(existing []ApplicationVolumeRecord, plan []PlannedVolume) error {
	planned := make(map[string]PlannedVolume, len(plan))
	for _, volume := range plan {
		planned[volume.ID] = volume
	}
	for _, current := range existing {
		next, ok := planned[current.ManifestID]
		mutable := current.Status == ApplicationVolumePlanned || current.Status == ApplicationVolumeReleased
		if !ok && !mutable {
			return fmt.Errorf(
				"volume %s is provisioned; release or delete its UUID %s before removing it from the application",
				current.ManifestID, current.ID,
			)
		}
		if ok && !mutable && (current.Driver != next.Driver || current.Scope != next.Scope) {
			return fmt.Errorf(
				"volume %s is provisioned as %s/%s and cannot change to %s/%s without export/import",
				current.ManifestID, current.Driver, current.Scope, next.Driver, next.Scope,
			)
		}
	}
	return nil
}

func applicationVolumeTopologyEqual(left, right ApplicationSpec) bool {
	if len(left.Volumes) != len(right.Volumes) {
		return false
	}
	for id, leftVolume := range left.Volumes {
		rightVolume, ok := right.Volumes[id]
		if !ok || normalizeApplicationVolumeSpec(leftVolume) != normalizeApplicationVolumeSpec(rightVolume) {
			return false
		}
	}
	serviceIDs := map[string]bool{}
	for id := range left.Services {
		serviceIDs[id] = true
	}
	for id := range right.Services {
		serviceIDs[id] = true
	}
	for serviceID := range serviceIDs {
		leftMounts := applicationVolumeMountSet(left.Services[serviceID].Mounts)
		rightMounts := applicationVolumeMountSet(right.Services[serviceID].Mounts)
		if len(leftMounts) != len(rightMounts) {
			return false
		}
		for key, readOnly := range leftMounts {
			if value, ok := rightMounts[key]; !ok || value != readOnly {
				return false
			}
		}
	}
	return true
}

func applicationVolumeMountSet(mounts []ApplicationVolumeMount) map[string]bool {
	set := make(map[string]bool, len(mounts))
	for _, mount := range mounts {
		set[mount.Volume+"\x00"+mount.Target] = mount.ReadOnly
	}
	return set
}

func (s *Store) SetApplicationVolumes(id string, volumes []ApplicationVolumeRecord) (ApplicationRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.applications[id]
	if !ok {
		return ApplicationRecord{}, ErrApplicationNotFound
	}
	record.Volumes = append([]ApplicationVolumeRecord(nil), volumes...)
	record.UpdatedAt = time.Now().UTC()
	s.applications[id] = cloneApplicationRecord(record)
	if err := s.persistLocked(); err != nil {
		return ApplicationRecord{}, err
	}
	return cloneApplicationRecord(record), nil
}

func (s *Store) ListApplicationVolumes() []ApplicationVolumeRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	volumes := []ApplicationVolumeRecord{}
	for _, application := range s.applications {
		volumes = append(volumes, cloneApplicationRecord(application).Volumes...)
	}
	sort.Slice(volumes, func(i, j int) bool {
		return volumes[i].ApplicationID+"\x00"+volumes[i].ManifestID < volumes[j].ApplicationID+"\x00"+volumes[j].ManifestID
	})
	return volumes
}

func (s *Store) GetApplicationVolume(id string) (ApplicationVolumeRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, application := range s.applications {
		for _, volume := range cloneApplicationRecord(application).Volumes {
			if volume.ID == id {
				return volume, nil
			}
		}
	}
	return ApplicationVolumeRecord{}, ErrApplicationVolumeNotFound
}

func applicationVolumeByManifestID(record ApplicationRecord, manifestID string) (ApplicationVolumeRecord, bool) {
	for _, volume := range record.Volumes {
		if volume.ManifestID == manifestID {
			return volume, true
		}
	}
	return ApplicationVolumeRecord{}, false
}

func managedApplicationVolumeName(id string) string {
	return strings.Trim(engineNamePattern.ReplaceAllString(strings.ToLower("xallet-"+id), "-"), "-.")
}
