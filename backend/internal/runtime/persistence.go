package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

const persistedStateVersion = 8

type persistedRuntimeState struct {
	Version          int                 `json:"version"`
	LocalIdentity    *LocalNodeIdentity  `json:"localIdentity,omitempty"`
	Nodes            []NodeRecord        `json:"nodes"`
	ControlEvents    []ControlEvent      `json:"controlEvents"`
	Workloads        []State             `json:"workloads,omitempty"`
	RuntimeManifests []Manifest          `json:"runtimeManifests,omitempty"`
	Applications     []ApplicationRecord `json:"applications,omitempty"`
	Pockets          []PocketRecord      `json:"pockets,omitempty"`
	Disks            []DiskRecord        `json:"disks,omitempty"`
	Drives           []DriveRecord       `json:"drives,omitempty"`
	DriveMounts      []DriveMountRecord  `json:"driveMounts,omitempty"`
	PairingTokens    []PairingToken      `json:"pairingTokens,omitempty"`
	SyncSeq          int64               `json:"syncSeq"`
}

func DefaultStatePath(root string) string {
	return filepath.Join(root, ".xallet", "state.json")
}

func NewPersistentStore(host HostKind, catalog Catalog, statePath string) (*Store, error) {
	return NewStoreWithBackend(host, catalog, statePath, StateBackendFS)
}

func (s *Store) loadPersistedState() error {
	// The snapshot store abstracts where the persistedRuntimeState blob lives
	// (fs -> state.json, sqlite -> runtime_state table). NewStore (memory) has
	// no snapshot store and returns early.
	if s.snapshot == nil {
		return nil
	}
	persisted, err := s.snapshot.load()
	if err != nil {
		return err
	}
	if persisted == nil {
		return nil
	}
	if persisted.Version < 0 || persisted.Version > persistedStateVersion {
		return fmt.Errorf("unsupported xallet runtime state version %d", persisted.Version)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if persisted.LocalIdentity != nil {
		identity := cloneLocalIdentity(*persisted.LocalIdentity)
		s.localIdentity = &identity
	}

	s.nodes = make(map[string]NodeRecord, len(persisted.Nodes))
	for _, node := range persisted.Nodes {
		node = normalizePersistedNode(node)
		s.nodes[node.NodeID] = cloneNode(node)
	}

	s.control = make([]ControlEvent, 0, len(persisted.ControlEvents))
	maxSeq := persisted.SyncSeq
	for _, event := range persisted.ControlEvents {
		event = normalizePersistedControlEvent(event)
		s.control = append(s.control, cloneControlEvent(event))
		if seq := controlEventSequence(event.ID); seq > maxSeq {
			maxSeq = seq
		}
	}
	s.syncSeq = maxSeq
	s.pairingTokens = map[string]PairingToken{}
	if persisted.Version >= 3 {
		now := time.Now().UTC()
		for _, token := range persisted.PairingTokens {
			if token.Token == "" || token.EntityID == "" || !token.UsedAt.IsZero() || !token.ExpiresAt.After(now) {
				continue
			}
			s.pairingTokens[token.Token] = clonePairingToken(token)
		}
	}
	if persisted.Version >= 4 {
		persistedIDs := make(map[string]bool, len(persisted.RuntimeManifests))
		persistedServices := make(map[string]bool, len(persisted.RuntimeManifests))
		for _, manifest := range persisted.RuntimeManifests {
			persistedIDs[manifest.ID] = true
			persistedServices[manifest.ServiceID] = true
		}
		for workloadID, existing := range s.manifests {
			if persistedServices[existing.ServiceID] && !persistedIDs[workloadID] {
				delete(s.manifests, workloadID)
				delete(s.states, workloadID)
			}
		}
		catalogBound := map[string]bool{}
		for _, manifest := range persisted.RuntimeManifests {
			if manifest.ID == "" || manifest.ServiceID == "" {
				continue
			}
			s.manifests[manifest.ID] = manifest
			s.ensurePocketLocked(manifest.ID, "", manifest.ServiceID)
			s.states[manifest.ID] = newWorkloadState(s.host, manifest, time.Now().UTC())
			if !catalogBound[manifest.ServiceID] {
				s.catalog.SetWorkloadID(manifest.ServiceID, manifest.ID)
				catalogBound[manifest.ServiceID] = true
			}
		}
	}
	if persisted.Version >= 2 {
		for _, workload := range persisted.Workloads {
			if workload.ServiceID == "" {
				continue
			}
			if _, err := uuid.Parse(workload.WorkloadID); err != nil {
				continue
			}
			manifest, ok := s.manifests[workload.WorkloadID]
			if !ok {
				manifest, ok = s.catalog.GetByServiceID(workload.ServiceID)
			}
			if !ok {
				continue
			}
			current, ok := s.states[manifest.ID]
			if !ok {
				for workloadID, candidate := range s.states {
					if candidate.ServiceID == workload.ServiceID {
						current = candidate
						delete(s.states, workloadID)
						ok = true
						break
					}
				}
			}
			if !ok {
				continue
			}
			delete(s.states, manifest.ID)
			if manifest.ID != workload.WorkloadID {
				delete(s.manifests, manifest.ID)
			}
			if persisted.Version < 4 {
				s.catalog.SetWorkloadID(workload.ServiceID, workload.WorkloadID)
			}
			manifest.ID = workload.WorkloadID
			s.manifests[workload.WorkloadID] = manifest
			workload.Host = s.host
			if workload.DesiredStatus == "" {
				switch workload.Status {
				case StatusStarting, StatusRunning, StatusStopping:
					workload.DesiredStatus = StatusRunning
				default:
					workload.DesiredStatus = StatusStopped
				}
			}
			if workload.Health.Status == "" {
				workload.Health = current.Health
			}
			if current.Status == StatusUnsupported {
				workload.Status = StatusUnsupported
				workload.DesiredStatus = StatusStopped
				workload.Process = nil
			}
			if workload.Logs == nil {
				workload.Logs = []string{}
			}
			s.states[workload.WorkloadID] = cloneState(workload)
		}
		s.applications = make(map[string]ApplicationRecord, len(persisted.Applications))
		for _, application := range persisted.Applications {
			if application.Status == "" {
				application.Status = ApplicationPlanned
			}
			if application.Instances == nil {
				application.Instances = []ApplicationInstance{}
			}
			s.applications[application.ID] = cloneApplicationRecord(application)
		}
		if persisted.Version >= 5 {
			s.disks = make(map[string]DiskRecord, len(persisted.Disks))
			for _, disk := range persisted.Disks {
				if disk.ID == "" {
					continue
				}
				s.disks[disk.ID] = cloneDisk(disk)
			}
		} else {
			s.disks = map[string]DiskRecord{}
		}
		if persisted.Version >= 6 {
			s.drives = make(map[string]DriveRecord, len(persisted.Drives))
			for _, drive := range persisted.Drives {
				if drive.ID == "" {
					continue
				}
				s.drives[drive.ID] = cloneDrive(drive)
			}
		} else {
			s.drives = map[string]DriveRecord{}
		}
		if persisted.Version >= 8 {
			s.driveMounts = make(map[string]DriveMountRecord, len(persisted.DriveMounts))
			for _, mount := range persisted.DriveMounts {
				if mount.DiskID == "" {
					continue
				}
				s.driveMounts[mount.DiskID] = cloneDriveMount(mount)
			}
		} else {
			s.driveMounts = map[string]DriveMountRecord{}
		}
		s.pockets = make(map[string]PocketRecord, len(persisted.Pockets))
		for _, pocket := range persisted.Pockets {
			if pocket.PocketID == "" {
				continue
			}
			pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
			s.pockets[pocket.PocketID] = pocket
		}
	} else {
		s.applications = map[string]ApplicationRecord{}
		s.disks = map[string]DiskRecord{}
		s.drives = map[string]DriveRecord{}
		s.driveMounts = map[string]DriveMountRecord{}
		s.pockets = map[string]PocketRecord{}
	}
	return nil
}

func (s *Store) persistLocked() error {
	if s.snapshot == nil {
		return nil
	}

	state := persistedRuntimeState{
		Version:          persistedStateVersion,
		LocalIdentity:    s.localIdentity,
		Nodes:            []NodeRecord{},
		ControlEvents:    []ControlEvent{},
		Workloads:        []State{},
		RuntimeManifests: []Manifest{},
		Applications:     []ApplicationRecord{},
		Pockets:          []PocketRecord{},
		Disks:            []DiskRecord{},
		Drives:           []DriveRecord{},
		DriveMounts:      []DriveMountRecord{},
		PairingTokens:    []PairingToken{},
		SyncSeq:          s.syncSeq,
	}
	now := time.Now().UTC()
	for tokenValue, token := range s.pairingTokens {
		if !token.UsedAt.IsZero() || !token.ExpiresAt.After(now) {
			delete(s.pairingTokens, tokenValue)
			continue
		}
		state.PairingTokens = append(state.PairingTokens, clonePairingToken(token))
	}
	for _, application := range s.applications {
		state.Applications = append(state.Applications, cloneApplicationRecord(application))
	}
	for _, pocket := range s.pockets {
		pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
		state.Pockets = append(state.Pockets, pocket)
	}
	for _, disk := range s.disks {
		state.Disks = append(state.Disks, cloneDisk(disk))
	}
	sort.Slice(state.Disks, func(i, j int) bool { return state.Disks[i].ID < state.Disks[j].ID })
	for _, drive := range s.drives {
		state.Drives = append(state.Drives, cloneDrive(drive))
	}
	sort.Slice(state.Drives, func(i, j int) bool { return state.Drives[i].ID < state.Drives[j].ID })
	for _, mount := range s.driveMounts {
		state.DriveMounts = append(state.DriveMounts, cloneDriveMount(mount))
	}
	sort.Slice(state.DriveMounts, func(i, j int) bool { return state.DriveMounts[i].DiskID < state.DriveMounts[j].DiskID })
	for _, manifest := range s.manifests {
		state.RuntimeManifests = append(state.RuntimeManifests, manifest)
	}
	for _, workload := range s.states {
		state.Workloads = append(state.Workloads, cloneState(workload))
	}
	sort.Slice(state.Workloads, func(i, j int) bool {
		return state.Workloads[i].WorkloadID < state.Workloads[j].WorkloadID
	})
	sort.Slice(state.Applications, func(i, j int) bool {
		return state.Applications[i].ID < state.Applications[j].ID
	})
	sort.Slice(state.Pockets, func(i, j int) bool {
		return state.Pockets[i].PocketID < state.Pockets[j].PocketID
	})
	sort.Slice(state.RuntimeManifests, func(i, j int) bool {
		return state.RuntimeManifests[i].ID < state.RuntimeManifests[j].ID
	})
	sort.Slice(state.PairingTokens, func(i, j int) bool {
		return state.PairingTokens[i].Token < state.PairingTokens[j].Token
	})
	if err := s.snapshot.save(&state); err != nil {
		return err
	}
	if s.controlPlane != nil {
		return s.controlPlane.SyncGraph(s.nodes, s.control)
	}
	return nil
}

func writeJSONAtomically(path string, payload any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create xallet state directory %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("create xallet state temp file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	encoder := json.NewEncoder(tmp)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(payload); err != nil {
		tmp.Close()
		return fmt.Errorf("encode xallet state %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close xallet state temp file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace xallet state %s: %w", path, err)
	}
	return nil
}

func controlEventSequence(id string) int64 {
	if !strings.HasPrefix(id, "ctl_") {
		return 0
	}
	var seq int64
	if _, err := fmt.Sscanf(id, "ctl_%d", &seq); err != nil {
		return 0
	}
	return seq
}

func normalizePersistedNode(node NodeRecord) NodeRecord {
	node.Roles = normalizeNodeRoles(node.Role, node.Roles, node.Capabilities)
	node.Role = node.Roles[0]
	node.Placement = normalizeNodePlacement(node.Placement)
	return node
}

func normalizeNodeRoles(role NodeRole, roles []NodeRole, capabilities []string) []NodeRole {
	seen := map[NodeRole]bool{}
	out := []NodeRole{}
	add := func(value NodeRole) {
		switch value {
		case NodeRoleHost, NodeRoleLink, NodeRoleSync:
			if !seen[value] {
				seen[value] = true
				out = append(out, value)
			}
		}
	}
	add(role)
	for _, value := range roles {
		add(value)
	}
	if len(out) == 0 {
		add(inferNodeRole(capabilities))
	}
	return out
}

func normalizePersistedControlEvent(event ControlEvent) ControlEvent {
	payload := clonePayload(event.Payload)
	if rawRole, ok := payload["role"].(string); ok {
		payload["role"] = normalizeNodeRole(NodeRole(rawRole), payloadCapabilities(payload["capabilities"]))
	}
	if rawPlacement, ok := payload["placement"].(string); ok {
		payload["placement"] = normalizeNodePlacement(NodePlacement(rawPlacement))
	}
	event.Payload = payload
	return event
}

func normalizeNodeRole(role NodeRole, capabilities []string) NodeRole {
	switch role {
	case NodeRoleHost, NodeRoleLink, NodeRoleSync:
		return role
	default:
		return inferNodeRole(capabilities)
	}
}

func inferNodeRole(capabilities []string) NodeRole {
	for _, capability := range capabilities {
		switch capability {
		case "sync.storeForward", "sync.presenceWatch", "sync.deliveryRetry":
			return NodeRoleSync
		}
	}
	for _, capability := range capabilities {
		switch capability {
		case "core.runtime", "workload.supervision", "local.secrets", "approval.authority", "route.execution":
			return NodeRoleHost
		}
	}
	return NodeRoleLink
}

func payloadCapabilities(raw any) []string {
	switch capabilities := raw.(type) {
	case []string:
		return append([]string(nil), capabilities...)
	case []any:
		out := make([]string, 0, len(capabilities))
		for _, capability := range capabilities {
			if value, ok := capability.(string); ok {
				out = append(out, value)
			}
		}
		return out
	default:
		return nil
	}
}

func normalizeNodePlacement(placement NodePlacement) NodePlacement {
	switch placement {
	case NodePlacementRemote:
		return NodePlacementRemote
	default:
		return NodePlacementDevice
	}
}
