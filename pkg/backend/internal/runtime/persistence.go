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

const persistedStateVersion = 14

type persistedRuntimeState struct {
	Version                      int                           `json:"version"`
	LocalIdentity                *LocalNodeIdentity            `json:"localIdentity,omitempty"`
	Nodes                        []NodeRecord                  `json:"nodes"`
	ControlEvents                []ControlEvent                `json:"controlEvents"`
	Loads                        []State                       `json:"loads,omitempty"`
	RuntimeManifests             []Manifest                    `json:"runtimeManifests,omitempty"`
	PocketRuntimes               []PocketRuntimeRecord         `json:"pocketRuntimes,omitempty"`
	Pockets                      []PocketRecord                `json:"pockets,omitempty"`
	Disks                        []DiskRecord                  `json:"disks,omitempty"`
	Drives                       []DriveRecord                 `json:"drives,omitempty"`
	DriveMounts                  []DriveMountRecord            `json:"driveMounts,omitempty"`
	PairingTokens                []PairingToken                `json:"pairingTokens,omitempty"`
	RuntimeComposition           *RuntimeComposition           `json:"runtimeComposition,omitempty"`
	RuntimeCompositionTransition *RuntimeCompositionTransition `json:"runtimeCompositionTransition,omitempty"`
	SyncSeq                      int64                         `json:"syncSeq"`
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
	if persisted.Version < 10 && len(persisted.Nodes) > 0 {
		return fmt.Errorf("xallet runtime state version %d predates protected node-key storage; reset local state and pair this Xallet again", persisted.Version)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if persisted.LocalIdentity != nil {
		identity := cloneLocalIdentity(*persisted.LocalIdentity)
		s.localIdentity = &identity
	}
	if persisted.Version >= 11 && persisted.RuntimeComposition != nil {
		composition := cloneRuntimeComposition(*persisted.RuntimeComposition)
		composition.Configured = true
		if err := validateRuntimeComposition(composition); err != nil {
			return fmt.Errorf("load persisted runtime composition: %w", err)
		}
		s.runtimeComposition = composition
		s.hasRuntimeComposition = true
	}
	if persisted.Version >= 14 && persisted.RuntimeCompositionTransition != nil {
		transition := *persisted.RuntimeCompositionTransition
		transition.Next = cloneRuntimeComposition(transition.Next)
		if transition.Previous != nil {
			previous := cloneRuntimeComposition(*transition.Previous)
			transition.Previous = &previous
		}
		if transition.Phase != runtimeCompositionTransitionPrepared && transition.Phase != runtimeCompositionTransitionDurable {
			return fmt.Errorf("load persisted runtime composition transition: unsupported phase %q", transition.Phase)
		}
		if err := validateRuntimeComposition(transition.Next); err != nil {
			return fmt.Errorf("load persisted runtime composition transition: %w", err)
		}
		if transition.Next.Revision != transition.ExpectedRevision+1 {
			return fmt.Errorf("load persisted runtime composition transition: revision does not follow expected revision")
		}
		if transition.HadPrevious != (transition.Previous != nil) {
			return fmt.Errorf("load persisted runtime composition transition: previous composition marker is inconsistent")
		}
		if transition.Previous != nil {
			if err := validateRuntimeComposition(*transition.Previous); err != nil {
				return fmt.Errorf("load persisted previous runtime composition transition: %w", err)
			}
			if transition.Previous.Revision != transition.ExpectedRevision {
				return fmt.Errorf("load persisted runtime composition transition: previous revision does not match expected revision")
			}
		}
		s.runtimeCompositionTransition = &transition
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
			pocket = normalizePersistedPocketRecord(pocket, s.manifests)
			if pocket.ApplicationID == "" {
				pocket.ApplicationID = persistedPocketProviderBinding(pocket.PocketID, s.pocketRuntimes)
			}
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

func persistedPocketProviderBinding(pocketID string, providers map[string]PocketRuntimeRecord) string {
	if _, found := providers[pocketID]; found {
		return pocketID
	}
	providerIDs := make([]string, 0, len(providers))
	for providerID := range providers {
		providerIDs = append(providerIDs, providerID)
	}
	sort.Strings(providerIDs)
	for _, providerID := range providerIDs {
		for _, planned := range providers[providerID].Plan.Items {
			if planned.PocketID == pocketID {
				return providerID
			}
		}
	}
	return ""
}

// normalizePersistedPocketRecord upgrades retired software Item kinds using
// the bound Package driver's execution semantics. Historical `layer` Items
// were executable software, so process/scripted drivers become Workers while
// OCI and virtual-machine drivers retain their distinct Container and
// virtualizer meanings. Unknown historical drivers fail toward Worker rather
// than preserving a retired product concept.
func normalizePersistedPocketRecord(pocket PocketRecord, manifests map[string]Manifest) PocketRecord {
	pocket.LoadIDs = append([]string(nil), pocket.LoadIDs...)
	pocket.Items = clonePocketItems(pocket.Items)
	for index := range pocket.Items {
		item := &pocket.Items[index]
		if item.Kind == "layer" {
			item.Kind = PocketItemWorker
			for _, loadID := range item.LoadIDs {
				manifest, found := manifests[loadID]
				if !found {
					continue
				}
				item.Kind = itemForManifest(manifest, loadID).Kind
				break
			}
		}
		if isPocketCoreItemKind(item.Kind) {
			item.Group = PocketItemGroupCore
		} else {
			item.Group = PocketItemGroupEdge
		}
		item.Materialization = pocketItemMaterialization(item.Kind)
	}
	return pocket
}

func (s *Store) persistLocked() error {
	if err := s.syncKernelLoadStatesLocked(); err != nil {
		return err
	}
	if s.snapshot == nil {
		return nil
	}
	if err := s.persistSnapshotLocked(); err != nil {
		return err
	}
	if s.controlPlane != nil {
		return s.controlPlane.SyncGraph(s.nodes, s.control)
	}
	return nil
}

// persistSnapshotLocked saves only runtime state. Callers changing graph or
// kernel Load state must use persistLocked instead. Keeping this boundary
// separate prevents post-snapshot graph failures from undoing a composition
// revision in memory after that revision was committed to the snapshot.
func (s *Store) persistSnapshotLocked() error {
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
	if s.hasRuntimeComposition {
		composition := cloneRuntimeComposition(s.runtimeComposition)
		state.RuntimeComposition = &composition
	}
	if s.runtimeCompositionTransition != nil {
		transition := *s.runtimeCompositionTransition
		transition.Next = cloneRuntimeComposition(transition.Next)
		if transition.Previous != nil {
			previous := cloneRuntimeComposition(*transition.Previous)
			transition.Previous = &previous
		}
		state.RuntimeCompositionTransition = &transition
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
	return s.snapshot.save(&state)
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
	node.NodeKind, node.PeerRole, node.ParentNodeID = normalizeNodeTopology(node.NodeKind, node.PeerRole, node.ParentNodeID)
	node.Placement = normalizeNodePlacement(node.Placement)
	return node
}

func payloadCapabilities(raw any) []string {
	if values, ok := raw.([]string); ok {
		return append([]string(nil), values...)
	}
	if values, ok := raw.([]any); ok {
		out := make([]string, 0, len(values))
		for _, value := range values {
			if text, ok := value.(string); ok {
				out = append(out, text)
			}
		}
		return out
	}
	return nil
}

func normalizeNodeTopology(kind NodeKind, peerRole PeerRole, parentNodeID string) (NodeKind, PeerRole, string) {
	switch kind {
	case NodeKindHost, NodeKindGuest:
	default:
		kind = ""
	}
	switch peerRole {
	case PeerRoleMain, PeerRoleSync, PeerRoleLink:
	default:
		peerRole = ""
	}

	if peerRole == "" {
		peerRole = PeerRoleLink
	}
	if kind == "" {
		switch peerRole {
		case PeerRoleMain:
			kind = NodeKindHost
		case PeerRoleSync:
			kind = NodeKindGuest
		}
	}
	if peerRole == PeerRoleMain {
		kind = NodeKindHost
		parentNodeID = ""
	}
	return kind, peerRole, strings.TrimSpace(parentNodeID)
}

func normalizePersistedControlEvent(event ControlEvent) ControlEvent {
	payload := clonePayload(event.Payload)
	if rawPlacement, ok := payload["placement"].(string); ok {
		payload["placement"] = normalizeNodePlacement(NodePlacement(rawPlacement))
	}
	event.Payload = payload
	return event
}

func normalizeNodePlacement(placement NodePlacement) NodePlacement {
	switch placement {
	case NodePlacementRemote:
		return NodePlacementRemote
	default:
		return NodePlacementDevice
	}
}
