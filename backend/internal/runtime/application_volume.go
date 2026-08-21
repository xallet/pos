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
	ErrPocketVolumeNotFound         = errors.New("application volume not found")
	ErrPocketVolumeInUse            = errors.New("application volume is in use")
	ErrPocketVolumeSnapshotNotFound = errors.New("application volume snapshot not found")
)

type PocketVolumeStatus string

const (
	PocketVolumePlanned  PocketVolumeStatus = "planned"
	PocketVolumeReady    PocketVolumeStatus = "ready"
	PocketVolumeAttached PocketVolumeStatus = "attached"
	PocketVolumeReleased PocketVolumeStatus = "released"
	PocketVolumeFailed   PocketVolumeStatus = "failed"
)

type PocketVolumeRecord struct {
	ID            string                   `json:"id"`
	ApplicationID string                   `json:"applicationId"`
	ManifestID    string                   `json:"manifestId"`
	Driver        string                   `json:"driver"`
	Scope         string                   `json:"scope"`
	Provider      string                   `json:"provider,omitempty"`
	Reference     string                   `json:"reference,omitempty"`
	Transfer      string                   `json:"transfer,omitempty"`
	Access        string                   `json:"access"`
	Lifecycle     string                   `json:"lifecycle"`
	Status        PocketVolumeStatus       `json:"status"`
	HostPath      string                   `json:"hostPath,omitempty"`
	EngineID      EngineID                 `json:"engineId,omitempty"`
	EngineName    string                   `json:"engineName,omitempty"`
	Attachments   []PocketVolumeAttachment `json:"attachments"`
	Snapshots     []PocketVolumeSnapshot   `json:"snapshots,omitempty"`
	LastError     string                   `json:"lastError,omitempty"`
	CreatedAt     time.Time                `json:"createdAt"`
	UpdatedAt     time.Time                `json:"updatedAt"`
}

// PocketVolumeSnapshot is a durable, privacy-safe record of an explicit XSI
// snapshot artifact. Archive paths never leave the host controller; a peer
// transport may later move the artifact after the usual grant and approval
// checks.
type PocketVolumeSnapshot struct {
	ID       string `json:"id"`
	VolumeID string `json:"volumeId"`
	// ManifestID is the portable logical volume identity. VolumeID is a
	// Computer-local runtime UUID and must never be used to bind a snapshot
	// to a different Computer's destination.
	ManifestID string                        `json:"volumeManifestId"`
	SizeBytes  int64                         `json:"sizeBytes"`
	SHA256     string                        `json:"sha256"`
	Handoffs   []PocketVolumeSnapshotHandoff `json:"handoffs,omitempty"`
	CreatedAt  time.Time                     `json:"createdAt"`
	RestoredAt *time.Time                    `json:"restoredAt,omitempty"`
}

type PocketVolumeSnapshotHandoffStatus string

const (
	PocketVolumeSnapshotHandoffRequested PocketVolumeSnapshotHandoffStatus = "requested"
	// Received confirms that the approved receiver Link peer has the archive in
	// its private inbox. It deliberately does not mean that a target Computer
	// imported, restored, or started the Pocket.
	PocketVolumeSnapshotHandoffReceived PocketVolumeSnapshotHandoffStatus = "received"
	// Imported and restored are signed target-Computer attestations. They never
	// move a Pocket automatically; they make completed external storage work
	// visible for an explicit later placement decision.
	PocketVolumeSnapshotHandoffImported  PocketVolumeSnapshotHandoffStatus = "imported"
	PocketVolumeSnapshotHandoffRestored  PocketVolumeSnapshotHandoffStatus = "restored"
	PocketVolumeSnapshotHandoffCancelled PocketVolumeSnapshotHandoffStatus = "cancelled"
	PocketVolumeSnapshotHandoffExpired   PocketVolumeSnapshotHandoffStatus = "expired"
)

type PocketVolumeSnapshotHandoffAttestation struct {
	Stage          PocketVolumeSnapshotHandoffStatus `json:"stage"`
	ComputerNodeID string                            `json:"computerNodeId"`
	TargetVolumeID string                            `json:"targetVolumeId"`
	OccurredAt     time.Time                         `json:"occurredAt"`
	Signature      string                            `json:"signature"`
}

// PocketVolumeSnapshotHandoff is a signed, expiring transfer intent. It has
// no archive path, credentials, or file bytes: a paired Nearby client performs
// the actual stream after receiving this metadata through its capability route.
type PocketVolumeSnapshotHandoff struct {
	ID                   string                                   `json:"id"`
	SnapshotID           string                                   `json:"snapshotId"`
	SourceComputerNodeID string                                   `json:"sourceComputerNodeId"`
	TargetComputerNodeID string                                   `json:"targetComputerNodeId"`
	ReceiverNodeID       string                                   `json:"receiverNodeId"`
	ReceiverCapability   string                                   `json:"receiverCapability"`
	Status               PocketVolumeSnapshotHandoffStatus        `json:"status"`
	ExpiresAt            time.Time                                `json:"expiresAt"`
	Signature            string                                   `json:"signature"`
	ReceivedAt           *time.Time                               `json:"receivedAt,omitempty"`
	ReceiptSignature     string                                   `json:"receiptSignature,omitempty"`
	Attestations         []PocketVolumeSnapshotHandoffAttestation `json:"attestations,omitempty"`
	CreatedAt            time.Time                                `json:"createdAt"`
	UpdatedAt            time.Time                                `json:"updatedAt"`
}

type PocketVolumeAttachment struct {
	PocketID   string    `json:"pocketId"`
	InstanceID string    `json:"instanceId"`
	ServiceID  string    `json:"serviceId"`
	EngineID   EngineID  `json:"engineId"`
	Target     string    `json:"target"`
	ReadOnly   bool      `json:"readOnly,omitempty"`
	AttachedAt time.Time `json:"attachedAt"`
}

type PocketVolumeView struct {
	PocketVolumeRecord
	UsageBytes     int64 `json:"usageBytes"`
	UsageAvailable bool  `json:"usageAvailable"`
}

func validatePocketVolumeAttachment(volume PocketVolumeRecord, instanceID string, readOnly bool) error {
	if volume.Access == "read-only-many" && !readOnly {
		return fmt.Errorf("volume %s is read-only-many and cannot accept a writable Pocket attachment", volume.ManifestID)
	}
	if volume.Access != "single-writer" || readOnly {
		return nil
	}
	for _, attachment := range volume.Attachments {
		if attachment.InstanceID != instanceID && !attachment.ReadOnly {
			return fmt.Errorf("volume %s already has a writable attachment for Pocket %s", volume.ManifestID, attachment.PocketID)
		}
	}
	return nil
}

func normalizePocketVolumeSpec(spec PocketVolumeSpec) PocketVolumeSpec {
	if spec.Driver == "" {
		spec.Driver = "xallet-local"
	}
	if spec.Scope == "" {
		if spec.Driver == "engine-local" {
			spec.Scope = "engine"
		} else if spec.Driver == "external" {
			spec.Scope = "provider"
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

func validatePocketVolumeSpecs(spec PocketSpec) error {
	for manifestID, raw := range spec.Volumes {
		if !applicationNamePattern.MatchString(manifestID) {
			return fmt.Errorf("volume %s has an invalid id", manifestID)
		}
		volume := normalizePocketVolumeSpec(raw)
		volume.Provider = strings.ToLower(strings.TrimSpace(volume.Provider))
		volume.Reference = strings.TrimSpace(volume.Reference)
		switch volume.Driver {
		case "xallet-local", "engine-local", "external":
		default:
			return fmt.Errorf("volume %s driver must be xallet-local, engine-local, or external", manifestID)
		}
		switch volume.Scope {
		case "host", "engine", "provider":
		default:
			return fmt.Errorf("volume %s scope must be host, engine, or provider", manifestID)
		}
		if volume.Driver == "xallet-local" && volume.Scope != "host" {
			return fmt.Errorf("volume %s using xallet-local must have host scope", manifestID)
		}
		if volume.Driver == "engine-local" && volume.Scope != "engine" {
			return fmt.Errorf("volume %s using engine-local must have engine scope", manifestID)
		}
		if volume.Driver == "external" {
			if volume.Scope != "provider" || volume.Provider == "" || volume.Reference == "" {
				return fmt.Errorf("volume %s using external must have provider scope, provider, and reference", manifestID)
			}
			if volume.Lifecycle != "retain" {
				return fmt.Errorf("volume %s using external must have retain lifecycle", manifestID)
			}
		} else if volume.Provider != "" || volume.Reference != "" {
			return fmt.Errorf("volume %s provider and reference are only valid for external storage", manifestID)
		}
		if volume.Transfer != "" && (volume.Driver != "xallet-local" || volume.Scope != "host" || volume.Transfer != "snapshot") {
			return fmt.Errorf("volume %s transfer must be snapshot on xallet-local host storage", manifestID)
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

func planPocketVolumes(spec PocketSpec, services []PlannedItem) ([]PlannedVolume, error) {
	byService := make(map[string]PlannedItem, len(services))
	for _, service := range services {
		byService[service.ItemID] = service
	}
	ids := make([]string, 0, len(spec.Volumes))
	for id := range spec.Volumes {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	planned := make([]PlannedVolume, 0, len(ids))
	for _, id := range ids {
		volumeSpec := normalizePocketVolumeSpec(spec.Volumes[id])
		volume := PlannedVolume{
			ID: id, Driver: volumeSpec.Driver, Scope: volumeSpec.Scope, Provider: volumeSpec.Provider, Reference: volumeSpec.Reference, Transfer: volumeSpec.Transfer,
			Access: volumeSpec.Access, Lifecycle: volumeSpec.Lifecycle,
		}
		writableInstances := 0
		engines := map[EngineID]bool{}
		for _, serviceID := range sortedItemIDs(spec.Items) {
			servicePlan := byService[serviceID]
			for _, mount := range spec.Items[serviceID].Mounts {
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

func reconcilePocketVolumeRecords(
	applicationID string,
	existing []PocketVolumeRecord,
	plan []PlannedVolume,
	now time.Time,
) []PocketVolumeRecord {
	byManifestID := make(map[string]PocketVolumeRecord, len(existing))
	for _, record := range existing {
		byManifestID[record.ManifestID] = record
	}
	result := make([]PocketVolumeRecord, 0, len(plan))
	for _, planned := range plan {
		record, ok := byManifestID[planned.ID]
		if !ok {
			record = PocketVolumeRecord{
				ID: uuid.NewString(), ApplicationID: applicationID, ManifestID: planned.ID,
				Status: PocketVolumePlanned, Attachments: []PocketVolumeAttachment{}, Snapshots: []PocketVolumeSnapshot{}, CreatedAt: now,
			}
		}
		record.ApplicationID = applicationID
		record.ManifestID = planned.ID
		record.Driver = planned.Driver
		record.Scope = planned.Scope
		record.Provider = planned.Provider
		record.Reference = planned.Reference
		record.Transfer = planned.Transfer
		record.Access = planned.Access
		record.Lifecycle = planned.Lifecycle
		record.UpdatedAt = now
		result = append(result, record)
	}
	return result
}

func validatePocketVolumeUpdate(existing []PocketVolumeRecord, plan []PlannedVolume) error {
	planned := make(map[string]PlannedVolume, len(plan))
	for _, volume := range plan {
		planned[volume.ID] = volume
	}
	for _, current := range existing {
		next, ok := planned[current.ManifestID]
		mutable := current.Status == PocketVolumePlanned || current.Status == PocketVolumeReleased
		if !ok && !mutable {
			return fmt.Errorf(
				"volume %s is provisioned; release or delete its UUID %s before removing it from the application",
				current.ManifestID, current.ID,
			)
		}
		if ok && !mutable && (current.Driver != next.Driver || current.Scope != next.Scope || current.Provider != next.Provider || current.Reference != next.Reference || current.Transfer != next.Transfer) {
			return fmt.Errorf(
				"volume %s is provisioned as %s/%s and cannot change storage binding without export/import or a new external attachment",
				current.ManifestID, current.Driver, current.Scope,
			)
		}
	}
	return nil
}

func pocketVolumeTopologyEqual(left, right PocketSpec) bool {
	if len(left.Volumes) != len(right.Volumes) {
		return false
	}
	for id, leftVolume := range left.Volumes {
		rightVolume, ok := right.Volumes[id]
		if !ok || normalizePocketVolumeSpec(leftVolume) != normalizePocketVolumeSpec(rightVolume) {
			return false
		}
	}
	serviceIDs := map[string]bool{}
	for id := range left.Items {
		serviceIDs[id] = true
	}
	for id := range right.Items {
		serviceIDs[id] = true
	}
	for serviceID := range serviceIDs {
		leftMounts := pocketVolumeMountSet(left.Items[serviceID].Mounts)
		rightMounts := pocketVolumeMountSet(right.Items[serviceID].Mounts)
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

func pocketVolumeMountSet(mounts []PocketVolumeMount) map[string]bool {
	set := make(map[string]bool, len(mounts))
	for _, mount := range mounts {
		set[mount.Volume+"\x00"+mount.Target] = mount.ReadOnly
	}
	return set
}

func (s *Store) SetPocketVolumes(id string, volumes []PocketVolumeRecord) (PocketRuntimeRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.pocketRuntimes[id]
	if !ok {
		return PocketRuntimeRecord{}, ErrPocketNotFound
	}
	record.Volumes = append([]PocketVolumeRecord(nil), volumes...)
	record.UpdatedAt = time.Now().UTC()
	s.pocketRuntimes[id] = clonePocketRuntimeRecord(record)
	if err := s.persistLocked(); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return clonePocketRuntimeRecord(record), nil
}

func (s *Store) ListPocketVolumes() []PocketVolumeRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	volumes := []PocketVolumeRecord{}
	for _, application := range s.pocketRuntimes {
		volumes = append(volumes, clonePocketRuntimeRecord(application).Volumes...)
	}
	sort.Slice(volumes, func(i, j int) bool {
		return volumes[i].ApplicationID+"\x00"+volumes[i].ManifestID < volumes[j].ApplicationID+"\x00"+volumes[j].ManifestID
	})
	return volumes
}

func (s *Store) GetPocketVolume(id string) (PocketVolumeRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, application := range s.pocketRuntimes {
		for _, volume := range clonePocketRuntimeRecord(application).Volumes {
			if volume.ID == id {
				return volume, nil
			}
		}
	}
	return PocketVolumeRecord{}, ErrPocketVolumeNotFound
}

func pocketVolumeByManifestID(record PocketRuntimeRecord, manifestID string) (PocketVolumeRecord, bool) {
	for _, volume := range record.Volumes {
		if volume.ManifestID == manifestID {
			return volume, true
		}
	}
	return PocketVolumeRecord{}, false
}

func managedApplicationVolumeName(id string) string {
	return strings.Trim(engineNamePattern.ReplaceAllString(strings.ToLower("xallet-"+id), "-"), "-.")
}
