package runtime

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// StateBackend selects where xalletd persists its durable state: the runtime
// snapshot (loads, applications, node graph, pairing tokens) and the
// relational control plane (entities, account links, grants, routes, audit).
//
//   - fs:      runtime snapshot in <statePath> (state.json); control plane in
//     control.db next to it. Strongest for portability/debugging.
//   - sqlite:  runtime snapshot and control plane in a single control.db
//     (SQLite, WAL). One-file and transactional.
//   - memory:  nothing persisted; ephemeral store for tests/dev.
type StateBackend string

const (
	StateBackendFS     StateBackend = "fs"
	StateBackendSQLite StateBackend = "sqlite"
	StateBackendMemory StateBackend = "memory"
)

// ParseStateBackend normalises a backend name, erroring on unknown values so
// misconfiguration is caught at startup rather than silently changing
// persistence mode.
func ParseStateBackend(value string) (StateBackend, error) {
	switch StateBackend(strings.ToLower(strings.TrimSpace(value))) {
	case "", StateBackendFS:
		return StateBackendFS, nil
	case StateBackendSQLite:
		return StateBackendSQLite, nil
	case StateBackendMemory:
		return StateBackendMemory, nil
	default:
		return "", fmt.Errorf("unknown state backend %q (want fs, sqlite, or memory)", value)
	}
}

// stateSnapshotStore abstracts where the persistedRuntimeState snapshot lives.
// Implementations: fs (state.json), sqlite (runtime_state table in control.db),
// and memory (no-op).
type stateSnapshotStore interface {
	// load returns the parsed snapshot, or (nil, nil) when none exists yet.
	load() (*persistedRuntimeState, error)
	// save persists the snapshot.
	save(*persistedRuntimeState) error
}

// NewStoreWithBackend constructs a Store backed by the given StateBackend. It
// keeps NewStore/NewPersistentStore working for existing callers and is what
// xalletd uses once XALLET_STATE_BACKEND is set.
func NewStoreWithBackend(host HostKind, catalog Catalog, statePath string, backend StateBackend) (*Store, error) {
	return NewStoreWithBackendAndNodeKeyStore(host, catalog, statePath, backend, nil)
}

// NewStoreWithBackendAndNodeKeyStore permits the production daemon to select
// a platform-backed signing-key provider before any persisted identity is
// loaded. Passing nil keeps the explicit file-development provider used by
// standalone tools and deterministic tests.
func NewStoreWithBackendAndNodeKeyStore(host HostKind, catalog Catalog, statePath string, backend StateBackend, keyStore NodeKeyStore) (*Store, error) {
	return NewStoreWithBackendAndNodeKeyStoreAndMigrator(host, catalog, statePath, backend, keyStore, nil)
}

// NewStoreWithBackendAndNodeKeyStoreAndMigrator lets the daemon supply the
// database Worker that owns durable schema evolution without coupling the
// Store to PHP, Static PHP, or any other migration implementation.
func NewStoreWithBackendAndNodeKeyStoreAndMigrator(host HostKind, catalog Catalog, statePath string, backend StateBackend, keyStore NodeKeyStore, migrator DatabaseMigrator) (*Store, error) {
	if keyStore == nil && backend != StateBackendMemory {
		keyStore = newFileNodeKeyStore(statePath)
	}
	switch backend {
	case StateBackendMemory:
		return NewStore(host, catalog), nil
	case StateBackendSQLite:
		return newSQLiteBackendStore(host, catalog, statePath, keyStore, migrator)
	default:
		return newFSBackendStore(host, catalog, statePath, keyStore, migrator)
	}
}

// newFSBackendStore builds a store backed by a JSON snapshot (state.json) plus
// a SQLite control plane (control.db). This is the historical default.
func newFSBackendStore(host HostKind, catalog Catalog, statePath string, keyStore NodeKeyStore, migrator DatabaseMigrator) (*Store, error) {
	store := NewStore(host, catalog)
	store.statePath = statePath
	if keyStore != nil {
		store.nodeKeyStore = keyStore
	}
	if statePath == "" {
		return store, nil
	}
	store.snapshot = &jsonSnapshotStore{path: statePath}
	if err := store.loadPersistedState(); err != nil {
		return nil, err
	}
	controlPlane, err := OpenControlPlane(statePath, store, migrator)
	if err != nil {
		return nil, err
	}
	store.controlPlane = controlPlane
	if err := store.initPersistentStore(); err != nil {
		controlPlane.Close()
		return nil, err
	}
	return store, nil
}

// newSQLiteBackendStore builds a store whose runtime snapshot and control
// plane both live in one SQLite database (control.db).
func newSQLiteBackendStore(host HostKind, catalog Catalog, statePath string, keyStore NodeKeyStore, migrator DatabaseMigrator) (*Store, error) {
	store := NewStore(host, catalog)
	store.statePath = statePath
	if keyStore != nil {
		store.nodeKeyStore = keyStore
	}

	controlPlane, err := OpenControlPlane(statePath, store, migrator)
	if err != nil {
		return nil, err
	}
	store.controlPlane = controlPlane
	store.snapshot = &sqliteSnapshotStore{db: controlPlane.db}
	if err := store.loadPersistedState(); err != nil {
		controlPlane.Close()
		return nil, err
	}
	if err := store.initPersistentStore(); err != nil {
		controlPlane.Close()
		return nil, err
	}
	return store, nil
}

// initPersistentStore performs the post-load identity + graph wiring shared by
// the durable backends (fs and sqlite).
func (s *Store) initPersistentStore() error {
	// A transition marker means the previous process stopped between Package
	// activation and marker cleanup. The snapshot already contains either the
	// old composition (prepared) or the new one (durable); clear only the marker
	// before normal startup reconciliation.
	if err := s.FinalizeRuntimeCompositionTransition(); err != nil {
		return fmt.Errorf("recover runtime composition transition: %w", err)
	}
	s.mu.Lock()
	// Loading the durable graph only requires the stable public identity. A
	// platform credential store can be locked, unavailable to a headless
	// session, or contain a damaged item; none of those conditions should stop
	// privacy-safe Computer observation. Operations that actually sign peer
	// traffic still call localIdentityForSigning and fail closed.
	if _, err := s.ensureLocalIdentityMetadataLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()

	controlPlane := s.controlPlane
	if controlPlane == nil {
		return nil
	}
	if err := s.restoreKernelLoadStates(); err != nil {
		return err
	}
	if err := controlPlane.ImportLegacyGraph(s.nodes, s.control); err != nil {
		return err
	}
	nodes, events, err := controlPlane.LoadGraph()
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.nodes = nodes
	s.control = events
	for _, event := range events {
		if seq := controlEventSequence(event.ID); seq > s.syncSeq {
			s.syncSeq = seq
		}
	}
	if err := s.persistLocked(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.mu.Unlock()
	return nil
}

// jsonSnapshotStore persists the runtime snapshot to a JSON file.
type jsonSnapshotStore struct {
	path string
}

func (s *jsonSnapshotStore) load() (*persistedRuntimeState, error) {
	payload, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read xallet runtime state %s: %w", s.path, err)
	}
	var persisted persistedRuntimeState
	if err := json.Unmarshal(payload, &persisted); err != nil {
		return nil, fmt.Errorf("decode xallet runtime state %s: %w", s.path, err)
	}
	return &persisted, nil
}

func (s *jsonSnapshotStore) save(persisted *persistedRuntimeState) error {
	return writeJSONAtomically(s.path, persisted)
}

// sqliteSnapshotStore persists the runtime snapshot into a runtime_state table
// of the same SQLite database used for the control plane.
type sqliteSnapshotStore struct {
	db *sql.DB
}

func (s *sqliteSnapshotStore) load() (*persistedRuntimeState, error) {
	var body string
	err := s.db.QueryRow(`SELECT body FROM runtime_state WHERE k = 'default'`).Scan(&body)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var persisted persistedRuntimeState
	if err := json.Unmarshal([]byte(body), &persisted); err != nil {
		return nil, fmt.Errorf("decode sqlite runtime state: %w", err)
	}
	return &persisted, nil
}

func (s *sqliteSnapshotStore) save(persisted *persistedRuntimeState) error {
	body, err := json.Marshal(persisted)
	if err != nil {
		return fmt.Errorf("encode sqlite runtime state: %w", err)
	}
	_, err = s.db.Exec(
		`INSERT INTO runtime_state(k, body) VALUES('default', ?)
		 ON CONFLICT(k) DO UPDATE SET body = excluded.body`,
		string(body),
	)
	return err
}

// memorySnapshotStore discards loads and stores; StateBackendMemory keeps
// everything in process memory.
type memorySnapshotStore struct{}

func (m *memorySnapshotStore) load() (*persistedRuntimeState, error) { return nil, nil }
func (m *memorySnapshotStore) save(*persistedRuntimeState) error     { return nil }
