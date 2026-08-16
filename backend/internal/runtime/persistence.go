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
	Version          int                   `json:"version"`
	LocalIdentity    *LocalNodeIdentity    `json:"localIdentity,omitempty"`
	Nodes            []NodeRecord          `json:"nodes"`
	ControlEvents    []ControlEvent        `json:"controlEvents"`
	Loads            []State               `json:"loads,omitempty"`
	RuntimeManifests []Manifest            `json:"runtimeManifests,omitempty"`
	PocketRuntimes   []PocketRuntimeRecord `json:"pocketRuntimes,omitempty"`
	Pockets          []PocketRecord        `json:"pockets,omitempty"`
	Disks            []DiskRecord          `json:"disks,omitempty"`
	Drives           []DriveRecord         `json:"drives,omitempty"`
	DriveMounts      []DriveMountRecord    `json:"driveMounts,omitempty"`
	PairingTokens    []PairingToken        `json:"pairingTokens,omitempty"`
	SyncSeq          int64                 `json:"syncSeq"`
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
		for loadID, existing := range s.manifests {
			if persistedServices[existing.ServiceID] && !persistedIDs[loadID] {
				delete(s.manifests, loadID)
				delete(s.states, loadID)
			}
		}
		catalogBound := map[string]bool{}
		for _, manifest := range persisted.RuntimeManifests {
			if manifest.ID == "" || manifest.ServiceID == "" {
				continue
			}
			s.manifests[manifest.ID] = manifest
			if manifest.ApplicationID == "" {
				s.ensureManifestPocketLocked(manifest)
			}
			s.states[manifest.ID] = newLoadState(s.host, manifest, time.Now().UTC())
			if manifest.ApplicationID == "" && !catalogBound[manifest.ServiceID] {
				s.catalog.SetLoadID(manifest.ServiceID, manifest.ID)
				catalogBound[manifest.ServiceID] = true
			}
		}
	}
	if persisted.Version >= 2 {
		for _, load := range persisted.Loads {
			if load.ServiceID == "" {
				continue
			}
			if _, err := uuid.Parse(load.LoadID); err != nil {
				continue
			}
			manifest, ok := s.manifests[load.LoadID]
			if !ok {
				manifest, ok = s.catalog.GetByServiceID(load.ServiceID)
			}
			if !ok {
				continue
			}
			current, ok := s.states[manifest.ID]
			if !ok {
				for loadID, candidate := range s.states {
					if candidate.ServiceID == load.ServiceID {
						current = candidate
						delete(s.states, loadID)
						ok = true
						break
					}
				}
			}
			if !ok {
				continue
			}
			delete(s.states, manifest.ID)
			if manifest.ID != load.LoadID {
				delete(s.manifests, manifest.ID)
			}
			if persisted.Version < 4 {
				s.catalog.SetLoadID(load.ServiceID, load.LoadID)
			}
			manifest.ID = load.LoadID
			s.manifests[load.LoadID] = manifest
			load.Host = s.host
			if load.DesiredStatus == "" {
				switch load.Status {
				case StatusStarting, StatusRunning, StatusStopping:
					load.DesiredStatus = StatusRunning
				default:
					load.DesiredStatus = StatusStopped
				}
			}
			if load.Health.Status == "" {
				load.Health = current.Health
			}
			if current.Status == StatusUnsupported {
				load.Status = StatusUnsupported
				load.DesiredStatus = StatusStopped
				load.Process = nil
			}
			if load.Logs == nil {
				load.Logs = []string{}
			}
			s.states[load.LoadID] = cloneState(load)
		}
		s.pocketRuntimes = make(map[string]PocketRuntimeRecord, len(persisted.PocketRuntimes))
		for _, application := range persisted.PocketRuntimes {
			if application.Status == "" {
				application.Status = PocketPlanned
			}
			if application.Loads == nil {
				application.Loads = []Load{}
			}
			s.pocketRuntimes[application.ID] = clonePocketRuntimeRecord(application)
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
			pocket.Items = clonePocketItems(pocket.Items)
			pocket.Setup = clonePocketSetup(pocket.Setup)
			pocket.Organizer = clonePocketOrganizer(pocket.Organizer)
			pocket.OrganizerState = clonePocketOrganizerState(pocket.OrganizerState)
			s.pockets[pocket.PocketID] = pocket
		}
		for _, application := range s.pocketRuntimes {
			s.syncApplicationPocketsLocked(application)
		}
	} else {
		s.pocketRuntimes = map[string]PocketRuntimeRecord{}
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
		Loads:            []State{},
		RuntimeManifests: []Manifest{},
		PocketRuntimes:   []PocketRuntimeRecord{},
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
	for _, application := range s.pocketRuntimes {
		state.PocketRuntimes = append(state.PocketRuntimes, clonePocketRuntimeRecord(application))
	}
	for _, pocket := range s.pockets {
		pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
		pocket.Items = clonePocketItems(pocket.Items)
		pocket.Setup = clonePocketSetup(pocket.Setup)
		pocket.Organizer = clonePocketOrganizer(pocket.Organizer)
		pocket.OrganizerState = clonePocketOrganizerState(pocket.OrganizerState)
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
	for _, load := range s.states {
		state.Loads = append(state.Loads, cloneState(load))
	}
	sort.Slice(state.Loads, func(i, j int) bool {
		return state.Loads[i].LoadID < state.Loads[j].LoadID
	})
	sort.Slice(state.PocketRuntimes, func(i, j int) bool {
		return state.PocketRuntimes[i].ID < state.PocketRuntimes[j].ID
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
		case "core.runtime", "load.supervision", "local.secrets", "approval.authority", "route.execution":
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
