package runtime

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const persistedStateVersion = 1

type persistedRuntimeState struct {
	Version       int                `json:"version"`
	LocalIdentity *LocalNodeIdentity `json:"localIdentity,omitempty"`
	Nodes         []NodeRecord       `json:"nodes"`
	ControlEvents []ControlEvent     `json:"controlEvents"`
	SyncSeq       int64              `json:"syncSeq"`
}

func DefaultStatePath(root string) string {
	return filepath.Join(root, ".xallet", "state.json")
}

func NewPersistentStore(host HostKind, catalog Catalog, statePath string) (*Store, error) {
	store := NewStore(host, catalog)
	store.statePath = statePath
	if statePath == "" {
		return store, nil
	}
	if err := store.loadPersistedState(); err != nil {
		return nil, err
	}
	store.mu.Lock()
	if _, err := store.ensureLocalIdentityLocked(); err != nil {
		store.mu.Unlock()
		return nil, err
	}
	if err := store.persistLocked(); err != nil {
		store.mu.Unlock()
		return nil, err
	}
	store.mu.Unlock()
	return store, nil
}

func (s *Store) loadPersistedState() error {
	if s.statePath == "" {
		return nil
	}

	payload, err := os.ReadFile(s.statePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read xallet runtime state %s: %w", s.statePath, err)
	}

	var persisted persistedRuntimeState
	if err := json.Unmarshal(payload, &persisted); err != nil {
		return fmt.Errorf("decode xallet runtime state %s: %w", s.statePath, err)
	}
	if persisted.Version != 0 && persisted.Version != persistedStateVersion {
		return fmt.Errorf("unsupported xallet runtime state version %d in %s", persisted.Version, s.statePath)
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
	return nil
}

func (s *Store) persistLocked() error {
	if s.statePath == "" {
		return nil
	}

	state := persistedRuntimeState{
		Version:       persistedStateVersion,
		LocalIdentity: s.localIdentity,
		Nodes:         make([]NodeRecord, 0, len(s.nodes)),
		ControlEvents: make([]ControlEvent, 0, len(s.control)),
		SyncSeq:       s.syncSeq,
	}
	for _, node := range s.nodes {
		state.Nodes = append(state.Nodes, cloneNode(node))
	}
	for _, event := range s.control {
		state.ControlEvents = append(state.ControlEvents, cloneControlEvent(event))
	}
	return writeJSONAtomically(s.statePath, state)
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
	node.Role = normalizeNodeRole(node.Role, node.Capabilities)
	node.Placement = normalizeNodePlacement(node.Placement)
	return node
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
