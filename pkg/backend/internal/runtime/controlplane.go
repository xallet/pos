package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	packagekernel "github.com/xallet/xallet/kernel"
	builderprotocol "github.com/xallet/xallet/protocol/builder"
	deliveryprotocol "github.com/xallet/xallet/protocol/delivery"
	workerprotocol "github.com/xallet/xallet/protocol/worker"
	_ "modernc.org/sqlite"
)

var (
	ErrControlPlaneNotConfigured = errors.New("entity control plane is not configured")
	ErrRoutingResourceNotFound   = errors.New("routing resource not found")
	ErrInvalidDeliveryTransition = packagekernel.ErrInvalidDeliveryTransition
)

type ControlPlane struct {
	db                       *sql.DB
	now                      func() time.Time
	client                   *http.Client
	wake                     chan struct{}
	stop                     chan struct{}
	once                     sync.Once
	store                    *Store
	identityStore            packagekernel.IdentityStore
	authorizationStore       packagekernel.AuthorizationStore
	profileStore             packagekernel.ProfileStore
	eventStore               packagekernel.EventStore
	deliveryStore            packagekernel.DeliveryStore
	auditStore               packagekernel.AuditStore
	loadAuthorizationStore   packagekernel.LoadAuthorizationStore
	operationStore           packagekernel.OperationStore
	observationGrantStore    packagekernel.ObservationGrantStore
	externalObservationStore packagekernel.ExternalObservationStore
	executionLeaseStore      packagekernel.ExecutionLeaseStore
	passkeyStore             packagekernel.PasskeyStore
	computerInventoryStore   packagekernel.ComputerInventoryStore
	linkBindingStore         packagekernel.LinkBindingStore
	linkCommandStore         packagekernel.LinkCommandStore
	nodeEndpointStore        packagekernel.NodeEndpointStore
	routeLeaseStore          packagekernel.RouteLeaseStore
	loadStateStore           packagekernel.LoadStateStore
	loadObservationStore     packagekernel.LoadObservationStore
	remoteLoadCommandStore   packagekernel.RemoteLoadCommandStore
	loadPlacementStore       packagekernel.LoadPlacementStore
	entityIngressStore       packagekernel.EntityIngressStore
	workerHandoffStore       packagekernel.WorkerHandoffStore
	peerGatewayReceiptStore  packagekernel.PeerGatewayReceiptStore
	loadReplicaStore         packagekernel.LoadReplicaStore
	remoteLoadLogNonceStore  packagekernel.RemoteLoadLogNonceStore
	replicationStore         packagekernel.ReplicationStore
	computerGraph            computerGraphRepository
	deliveryExecutorMu       sync.RWMutex
	deliveryExecutor         EventDeliveryExecutor
	allowDeliveryFallback    bool
	inventoryObservation     chan struct{}
	builderObserverMu        sync.RWMutex
	builderPackageObserver   BuilderPackageObserver
	allowBuilderFallback     bool
	packageObserver          PackageObserver
	computerObserver         ComputerPackageObserver
	allowComputerFallback    bool
	installerObserver        InstallerPackageObserver
	allowInstallerFallback   bool
	ociObserver              OCIPackageObserver
	allowOCIFallback         bool
	virtualizerObserver      VirtualizerPackageObserver
	allowVirtualizerFallback bool
	processObserverMu        sync.RWMutex
	processObserver          ComputerProcessPackageObserver
	allowProcessFallback     bool
	displayObserverMu        sync.RWMutex
	displayObserver          DisplayPackageObserver
	allowDisplayFallback     bool
	packetObserver           PacketPackageObserver
	observationPolicyMu      sync.RWMutex
	observationPolicies      map[string]observationPackagePolicy
	observationManifests     map[string]PluginManifest
	observationComposition   bool
}

// BuilderPackageObserver is the narrow boundary used by the control plane to
// ask an independently running Builder Package for normalized local package
// facts. The callback never returns executable paths or provider output.
type BuilderPackageObserver func(context.Context, time.Time, []builderprotocol.Candidate) ([]HostRuntimePackage, error)

// PackageObserver is the narrow boundary used by the control plane to ask a
// registry-selected Package Observer for normalized local Package and
// relationship facts. The callback contains no software-family vocabulary.
type PackageObserver func(context.Context, time.Time) ([]HostRuntimePackage, []HostRuntimeRelation, error)

// ComputerPackageObserver is the normalized boundary for the Organizer
// Package that observes placement-safe host environment facts.
type ComputerPackageObserver func(context.Context, time.Time) (Computer, error)

// InstallerPackageObserver is the normalized boundary for installer Manager
// Packages, including their installed-package and relationship observations.
type InstallerPackageObserver func(context.Context, time.Time) ([]HostRuntimePackage, []HostRuntimeInstallation, []HostRuntimeRelation, error)

// OCIPackageObserver is the normalized boundary for Container Manager and
// container Builder observations.
type OCIPackageObserver func(context.Context, time.Time) ([]HostRuntimePackage, error)

// VirtualizerPackageObserver is the normalized boundary for Organizer
// Packages that provide guest Computer environments.
type VirtualizerPackageObserver func(context.Context, time.Time) ([]HostRuntimePackage, []HostRuntimeRelation, error)

// ComputerProcessPackageObserver is the normalized boundary for the process
// observation Organizer Package.
type ComputerProcessPackageObserver func(context.Context, time.Time) (ComputerProcessObservation, error)

// DisplayPackageObserver is the normalized boundary for the display
// observation Organizer Package.
type DisplayPackageObserver func(context.Context, time.Time) (HostRuntimeDisplay, error)

// PacketPackageObserver is the boundary for Organizer Packages that observe
// privacy-safe Volume, Network, and Peripheral facts.
type PacketPackageObserver func(context.Context, time.Time) ([]HostRuntimePackage, []HostRuntimePacket, []HostRuntimeRelation, error)

// SetEventDeliveryExecutor attaches the selected event-consumer Package
// boundary. A nil executor leaves only the explicitly enabled development
// fallback available.
func (c *ControlPlane) SetEventDeliveryExecutor(executor EventDeliveryExecutor) {
	if c == nil {
		return
	}
	c.deliveryExecutorMu.Lock()
	c.deliveryExecutor = executor
	c.deliveryExecutorMu.Unlock()
}

// SetEventDeliveryFallback controls the direct HTTP development path. An
// explicit RuntimeComposition must provide the HTTP delivery Worker instead.
func (c *ControlPlane) SetEventDeliveryFallback(enabled bool) {
	if c == nil {
		return
	}
	c.deliveryExecutorMu.Lock()
	c.allowDeliveryFallback = enabled
	c.deliveryExecutorMu.Unlock()
}

func (c *ControlPlane) eventDeliveryExecutorSnapshot() (EventDeliveryExecutor, bool) {
	if c == nil {
		return nil, false
	}
	c.deliveryExecutorMu.RLock()
	defer c.deliveryExecutorMu.RUnlock()
	return c.deliveryExecutor, c.allowDeliveryFallback
}

func (c *ControlPlane) SetBuilderPackageObserver(observer BuilderPackageObserver) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.builderPackageObserver = observer
	c.builderObserverMu.Unlock()
}

// SetBuilderPackageFallback controls the development-only in-process probe.
// Explicit RuntimeComposition profiles disable it so removing a Builder
// Package really removes that capability from the Computer.
func (c *ControlPlane) SetBuilderPackageFallback(enabled bool) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.allowBuilderFallback = enabled
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetPackageObserver(observer PackageObserver) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.packageObserver = observer
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetComputerPackageObserver(observer ComputerPackageObserver) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.computerObserver = observer
	c.builderObserverMu.Unlock()
}

// SetComputerPackageFallback controls the development-only in-process host
// environment probe. Explicit compositions disable it when the Computer
// Observer Organizer Package is not selected.
func (c *ControlPlane) SetComputerPackageFallback(enabled bool) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.allowComputerFallback = enabled
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetInstallerPackageObserver(observer InstallerPackageObserver) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.installerObserver = observer
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetInstallerPackageFallback(enabled bool) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.allowInstallerFallback = enabled
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetOCIPackageObserver(observer OCIPackageObserver) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.ociObserver = observer
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetOCIPackageFallback(enabled bool) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.allowOCIFallback = enabled
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetVirtualizerPackageObserver(observer VirtualizerPackageObserver) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.virtualizerObserver = observer
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetVirtualizerPackageFallback(enabled bool) {
	if c == nil {
		return
	}
	c.builderObserverMu.Lock()
	c.allowVirtualizerFallback = enabled
	c.builderObserverMu.Unlock()
}

func (c *ControlPlane) SetComputerProcessPackageObserver(observer ComputerProcessPackageObserver) {
	if c == nil {
		return
	}
	c.processObserverMu.Lock()
	c.processObserver = observer
	c.processObserverMu.Unlock()
}

// SetComputerProcessPackageFallback controls the development-only in-process
// process probe. Explicit RuntimeComposition profiles disable it so removing
// the Organizer Package removes that observation capability from the Computer.
func (c *ControlPlane) SetComputerProcessPackageFallback(enabled bool) {
	if c == nil {
		return
	}
	c.processObserverMu.Lock()
	c.allowProcessFallback = enabled
	c.processObserverMu.Unlock()
}

func (c *ControlPlane) SetDisplayPackageObserver(observer DisplayPackageObserver) {
	if c == nil {
		return
	}
	c.displayObserverMu.Lock()
	c.displayObserver = observer
	c.displayObserverMu.Unlock()
}

func (c *ControlPlane) SetPacketPackageObserver(observer PacketPackageObserver) {
	if c == nil {
		return
	}
	c.displayObserverMu.Lock()
	c.packetObserver = observer
	c.displayObserverMu.Unlock()
}

// SetDisplayPackageFallback controls the development-only in-process display
// probe. Explicit compositions disable it when no display Package is chosen.
func (c *ControlPlane) SetDisplayPackageFallback(enabled bool) {
	if c == nil {
		return
	}
	c.displayObserverMu.Lock()
	c.allowDisplayFallback = enabled
	c.displayObserverMu.Unlock()
}

func (c *ControlPlane) builderPackageObserverSnapshot() BuilderPackageObserver {
	if c == nil {
		return nil
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.builderPackageObserver
}

func (c *ControlPlane) builderPackageFallbackEnabled() bool {
	if c == nil {
		return false
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.allowBuilderFallback
}

func (c *ControlPlane) packageObserverSnapshot() PackageObserver {
	if c == nil {
		return nil
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.packageObserver
}

func (c *ControlPlane) computerPackageObserverSnapshot() ComputerPackageObserver {
	if c == nil {
		return nil
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.computerObserver
}

func (c *ControlPlane) computerPackageFallbackEnabled() bool {
	if c == nil {
		return false
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.allowComputerFallback
}

func (c *ControlPlane) installerPackageObserverSnapshot() InstallerPackageObserver {
	if c == nil {
		return nil
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.installerObserver
}

func (c *ControlPlane) installerPackageFallbackEnabled() bool {
	if c == nil {
		return false
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.allowInstallerFallback
}

func (c *ControlPlane) ociPackageObserverSnapshot() OCIPackageObserver {
	if c == nil {
		return nil
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.ociObserver
}

func (c *ControlPlane) ociPackageFallbackEnabled() bool {
	if c == nil {
		return false
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.allowOCIFallback
}

func (c *ControlPlane) virtualizerPackageObserverSnapshot() VirtualizerPackageObserver {
	if c == nil {
		return nil
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.virtualizerObserver
}

func (c *ControlPlane) virtualizerPackageFallbackEnabled() bool {
	if c == nil {
		return false
	}
	c.builderObserverMu.RLock()
	defer c.builderObserverMu.RUnlock()
	return c.allowVirtualizerFallback
}

func (c *ControlPlane) computerProcessPackageObserverSnapshot() ComputerProcessPackageObserver {
	if c == nil {
		return nil
	}
	c.processObserverMu.RLock()
	defer c.processObserverMu.RUnlock()
	return c.processObserver
}

func (c *ControlPlane) computerProcessPackageFallbackEnabled() bool {
	if c == nil {
		return false
	}
	c.processObserverMu.RLock()
	defer c.processObserverMu.RUnlock()
	return c.allowProcessFallback
}

func (c *ControlPlane) displayPackageObserverSnapshot() DisplayPackageObserver {
	if c == nil {
		return nil
	}
	c.displayObserverMu.RLock()
	defer c.displayObserverMu.RUnlock()
	return c.displayObserver
}

func (c *ControlPlane) packetPackageObserverSnapshot() PacketPackageObserver {
	if c == nil {
		return nil
	}
	c.displayObserverMu.RLock()
	defer c.displayObserverMu.RUnlock()
	return c.packetObserver
}

func (c *ControlPlane) displayPackageFallbackEnabled() bool {
	if c == nil {
		return false
	}
	c.displayObserverMu.RLock()
	defer c.displayObserverMu.RUnlock()
	return c.allowDisplayFallback
}

func OpenControlPlane(statePath string, store *Store, migrators ...DatabaseMigrator) (*ControlPlane, error) {
	path := DatabasePath(statePath)
	dsn := path
	if statePath == "" {
		// No durable path: use an ephemeral in-memory database so the control
		// plane (routing, grants, etc.) still functions without touching disk.
		dsn = "file:xallet-control?mode=memory&cache=shared"
		path = dsn
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && statePath != "" {
		return nil, fmt.Errorf("create control plane directory: %w", err)
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open control plane: %w", err)
	}
	db.SetMaxOpenConns(1)
	cp := &ControlPlane{db: db, now: func() time.Time { return time.Now().UTC() }, wake: make(chan struct{}, 1), stop: make(chan struct{}), store: store, identityStore: &sqliteIdentityStore{db: db}, authorizationStore: &sqliteAuthorizationStore{db: db}, profileStore: &sqliteProfileStore{db: db}, eventStore: &sqliteEventStore{db: db}, deliveryStore: &sqliteDeliveryStore{db: db}, auditStore: &sqliteAuditStore{db: db}, loadAuthorizationStore: &sqliteLoadAuthorizationStore{db: db}, operationStore: &sqliteOperationStore{db: db}, observationGrantStore: &sqliteObservationGrantStore{db: db}, externalObservationStore: &sqliteExternalObservationStore{db: db}, executionLeaseStore: &sqliteExecutionLeaseStore{db: db}, passkeyStore: &sqlitePasskeyStore{db: db}, computerInventoryStore: &sqliteComputerInventoryStore{db: db}, linkBindingStore: &sqliteLinkBindingStore{db: db}, linkCommandStore: &sqliteLinkCommandStore{db: db}, nodeEndpointStore: &sqliteNodeEndpointStore{db: db}, routeLeaseStore: &sqliteRouteLeaseStore{db: db}, loadStateStore: &sqliteLoadStateStore{db: db}, loadObservationStore: &sqliteLoadObservationStore{db: db}, remoteLoadCommandStore: &sqliteRemoteLoadCommandStore{db: db}, loadPlacementStore: &sqliteLoadPlacementStore{db: db}, entityIngressStore: &sqliteEntityIngressStore{db: db}, workerHandoffStore: &sqliteWorkerHandoffStore{db: db}, peerGatewayReceiptStore: &sqlitePeerGatewayReceiptStore{db: db}, loadReplicaStore: &sqliteLoadReplicaStore{db: db}, remoteLoadLogNonceStore: &sqliteRemoteLoadLogNonceStore{db: db}, replicationStore: &sqliteReplicationStore{db: db}, inventoryObservation: make(chan struct{}, 1), allowBuilderFallback: true, allowComputerFallback: true, allowInstallerFallback: true, allowOCIFallback: true, allowVirtualizerFallback: true, allowProcessFallback: true, allowDisplayFallback: true, allowDeliveryFallback: true, observationPolicies: map[string]observationPackagePolicy{}, observationManifests: map[string]PluginManifest{}}
	cp.client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var migratedByWorker bool
	for _, migrator := range migrators {
		if migrator == nil || statePath == "" {
			continue
		}
		if err := migrator.Migrate(context.Background(), path); err != nil {
			db.Close()
			return nil, fmt.Errorf("run control-plane database migration Worker: %w", err)
		}
		migratedByWorker = true
		break
	}
	// The Go migration remains only for in-process memory databases, tests, and
	// callers that have not supplied the PHP Worker yet. xalletd passes a
	// DatabaseMigrator for every durable production backend.
	if !migratedByWorker {
		if err := cp.migrate(); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err := cp.recoverInterruptedOperations(); err != nil {
		db.Close()
		return nil, fmt.Errorf("recover interrupted control-plane operations: %w", err)
	}
	computerGraph, err := openComputerGraphRepository(statePath)
	if err != nil {
		db.Close()
		return nil, err
	}
	cp.computerGraph = computerGraph
	if err := cp.hydrateComputerGraphs(context.Background()); err != nil {
		_ = computerGraph.Close()
		db.Close()
		return nil, err
	}
	return cp, nil
}

func (c *ControlPlane) Close() error {
	c.once.Do(func() { close(c.stop) })
	var graphErr error
	if c.computerGraph != nil {
		graphErr = c.computerGraph.Close()
	}
	return errors.Join(graphErr, c.db.Close())
}

func (c *ControlPlane) migrate() error {
	statements := []string{
		`PRAGMA journal_mode=WAL`, `PRAGMA foreign_keys=ON`,
		`CREATE TABLE IF NOT EXISTS schema_migrations(version INTEGER PRIMARY KEY)`,
		`CREATE TABLE IF NOT EXISTS runtime_state(k TEXT PRIMARY KEY, body TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS graph_nodes(node_id TEXT PRIMARY KEY, body TEXT NOT NULL, entity_id TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS graph_control_events(id TEXT PRIMARY KEY, body TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS entities(id TEXT PRIMARY KEY, display_name TEXT NOT NULL, coordinator_node_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS profiles(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL UNIQUE, display_name TEXT NOT NULL, status TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS profile_identities(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, kind TEXT NOT NULL, label TEXT NOT NULL, status TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS profile_identity_memberships(profile_id TEXT NOT NULL, identity_id TEXT NOT NULL, role TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY(profile_id,identity_id))`,
		`CREATE TABLE IF NOT EXISTS entity_security(entity_id TEXT PRIMARY KEY, passphrase_salt BLOB NOT NULL, passphrase_verifier BLOB NOT NULL, recovery_secret_hash BLOB NOT NULL, recovery_secret_cipher BLOB NOT NULL, recovery_secret_nonce BLOB NOT NULL, kdf_iterations INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS entity_seeds(entity_id TEXT PRIMARY KEY, schema TEXT NOT NULL, word_encoding TEXT NOT NULL, word_count INTEGER NOT NULL, derivation TEXT NOT NULL, entity_public_key TEXT NOT NULL, owner_public_key TEXT NOT NULL, fingerprint TEXT NOT NULL, coordinator_binding TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS identity_passkeys(id TEXT PRIMARY KEY, identity_id TEXT NOT NULL, label TEXT NOT NULL, credential BLOB NOT NULL, created_at TEXT NOT NULL, last_used_at TEXT, disabled_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS identity_passkey_ceremonies(id TEXT PRIMARY KEY, identity_id TEXT NOT NULL, purpose TEXT NOT NULL, session BLOB NOT NULL, expires_at TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS identity_sessions(id TEXT PRIMARY KEY, identity_id TEXT NOT NULL, token_hash BLOB NOT NULL UNIQUE, expires_at TEXT NOT NULL, created_at TEXT NOT NULL, last_used_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS account_links(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, adapter_id TEXT NOT NULL, provider TEXT NOT NULL, provider_account_id TEXT NOT NULL, label TEXT NOT NULL, status TEXT NOT NULL, metadata TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(entity_id,adapter_id,provider,provider_account_id))`,
		`CREATE TABLE IF NOT EXISTS account_bindings(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, account_link_id TEXT NOT NULL, node_id TEXT NOT NULL, adapter_id TEXT NOT NULL DEFAULT '', provider_account_id TEXT NOT NULL DEFAULT '', session_ref TEXT NOT NULL DEFAULT '', capabilities TEXT NOT NULL, status TEXT NOT NULL, priority INTEGER NOT NULL DEFAULT 0, metadata TEXT NOT NULL DEFAULT '{}', last_seen TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(account_link_id,node_id,session_ref))`,
		`CREATE TABLE IF NOT EXISTS node_endpoints(id TEXT PRIMARY KEY, node_id TEXT NOT NULL, capability TEXT NOT NULL, url TEXT NOT NULL, enabled INTEGER NOT NULL, last_status_code INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '', last_attempt_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(node_id,capability,url))`,
		`CREATE TABLE IF NOT EXISTS grants(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, name TEXT NOT NULL, account_link_id TEXT NOT NULL, event_types TEXT NOT NULL, allowed_fields TEXT NOT NULL, approval TEXT NOT NULL, enabled INTEGER NOT NULL, revoked_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS routes(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, name TEXT NOT NULL, account_link_id TEXT NOT NULL, event_type TEXT NOT NULL DEFAULT '', grant_id TEXT NOT NULL, target_capability TEXT NOT NULL, target_placement TEXT NOT NULL DEFAULT '', preferred_node_id TEXT NOT NULL DEFAULT '', enabled INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS channel_events(id TEXT PRIMARY KEY, account_link_id TEXT NOT NULL DEFAULT '', provider_event_id TEXT NOT NULL DEFAULT '', logical_key TEXT NOT NULL DEFAULT '', body TEXT NOT NULL, received_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS canonical_events(content_id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, account_link_id TEXT NOT NULL, identity_body TEXT NOT NULL, event_body TEXT NOT NULL, identity_strength TEXT NOT NULL, first_observed_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS event_observations(id TEXT PRIMARY KEY, event_id TEXT NOT NULL, content_id TEXT NOT NULL DEFAULT '', binding_id TEXT NOT NULL DEFAULT '', node_id TEXT NOT NULL DEFAULT '', adapter_id TEXT NOT NULL DEFAULT '', provider_event_id TEXT NOT NULL DEFAULT '', payload_cid TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '{}', observed_at TEXT NOT NULL, UNIQUE(event_id,binding_id,node_id))`,
		`CREATE TABLE IF NOT EXISTS quarantined_events(event_id TEXT PRIMARY KEY, body TEXT NOT NULL, reason TEXT NOT NULL, created_at TEXT NOT NULL, resolved_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS deliveries(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, event_id TEXT NOT NULL, content_id TEXT NOT NULL DEFAULT '', route_id TEXT NOT NULL, grant_id TEXT NOT NULL, target_capability TEXT NOT NULL, selected_node_id TEXT NOT NULL DEFAULT '', endpoint_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, envelope BLOB NOT NULL, idempotency_key TEXT NOT NULL UNIQUE, attempt_count INTEGER NOT NULL DEFAULT 0, next_attempt_at TEXT, last_status_code INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '', approved_at TEXT, rejected_at TEXT, delivered_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS execution_leases(action_key TEXT PRIMARY KEY, account_link_id TEXT NOT NULL, holder_node_id TEXT NOT NULL, token TEXT NOT NULL, expires_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS replication_events(seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, origin_node_id TEXT NOT NULL, entity_id TEXT NOT NULL, kind TEXT NOT NULL, resource_id TEXT NOT NULL, body BLOB NOT NULL, occurred_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS resource_versions(kind TEXT NOT NULL, resource_id TEXT NOT NULL, occurred_at TEXT NOT NULL, origin_node_id TEXT NOT NULL, PRIMARY KEY(kind,resource_id))`,
		`CREATE TABLE IF NOT EXISTS replication_peers(node_id TEXT PRIMARY KEY, pull_cursor INTEGER NOT NULL DEFAULT 0, push_cursor INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '', last_sync_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS host_runtime_inventories(node_id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, environment TEXT NOT NULL DEFAULT '{}', engines TEXT NOT NULL, packages TEXT NOT NULL DEFAULT '[]', workers TEXT NOT NULL DEFAULT '[]', containers TEXT NOT NULL DEFAULT '[]', packets TEXT NOT NULL DEFAULT '[]', relations TEXT NOT NULL DEFAULT '[]', installations TEXT NOT NULL DEFAULT '[]', display TEXT NOT NULL DEFAULT '{}', observed_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS package_observation_grants(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, package_id TEXT NOT NULL, node_id TEXT NOT NULL DEFAULT '', allow_details INTEGER NOT NULL, enabled INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(entity_id,package_id,node_id))`,
		`CREATE TABLE IF NOT EXISTS external_runtime_observations(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, node_id TEXT NOT NULL, package_id TEXT NOT NULL, payload TEXT NOT NULL, observed_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_placements(load_id TEXT PRIMARY KEY, pocket_id TEXT NOT NULL DEFAULT '', service_id TEXT NOT NULL, entity_id TEXT NOT NULL, target_node_id TEXT NOT NULL, guest_computer_id TEXT NOT NULL DEFAULT '', package_id TEXT NOT NULL DEFAULT '', engine_id TEXT NOT NULL, revision INTEGER NOT NULL, status TEXT NOT NULL, reason TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS route_leases(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, pocket_id TEXT NOT NULL, route_key TEXT NOT NULL, source_node_id TEXT NOT NULL, target_node_id TEXT NOT NULL, network TEXT NOT NULL DEFAULT '', from_service TEXT NOT NULL, to_service TEXT NOT NULL, endpoint TEXT NOT NULL, hostname TEXT NOT NULL DEFAULT '', protocol TEXT NOT NULL, visibility TEXT NOT NULL DEFAULT '', gateway_port INTEGER NOT NULL DEFAULT 0, backend_ports TEXT NOT NULL DEFAULT '[]', revision INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL, expires_at TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(pocket_id,route_key))`,
		// A local receipt makes the signed XNI gateway request one-time within
		// its validity window. It intentionally records no request path, query,
		// headers, or body.
		`CREATE TABLE IF NOT EXISTS peer_gateway_receipts(signature_hash TEXT PRIMARY KEY, source_node_id TEXT NOT NULL, route_lease_id TEXT NOT NULL, expires_at TEXT NOT NULL, accepted_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_grants(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, name TEXT NOT NULL, service_id TEXT NOT NULL, target_node_id TEXT NOT NULL DEFAULT '', actions TEXT NOT NULL, approval TEXT NOT NULL, enabled INTEGER NOT NULL, revoked_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_approvals(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, grant_id TEXT NOT NULL, load_id TEXT NOT NULL, service_id TEXT NOT NULL, target_node_id TEXT NOT NULL, placement_revision INTEGER NOT NULL, action TEXT NOT NULL, status TEXT NOT NULL, requested_by_node_id TEXT NOT NULL, approved_by_node_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_states(load_id TEXT PRIMARY KEY, service_id TEXT NOT NULL, builder_package_id TEXT NOT NULL DEFAULT '', desired_status TEXT NOT NULL, status TEXT NOT NULL, health_status TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_observations(load_id TEXT NOT NULL, node_id TEXT NOT NULL, pocket_id TEXT NOT NULL DEFAULT '', item_id TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL DEFAULT '', service_id TEXT NOT NULL, entity_id TEXT NOT NULL, placement_revision INTEGER NOT NULL, builder_package_id TEXT NOT NULL DEFAULT '', desired_status TEXT NOT NULL, status TEXT NOT NULL, message TEXT NOT NULL DEFAULT '', health TEXT NOT NULL, instance_count INTEGER NOT NULL DEFAULT 0, process TEXT NOT NULL DEFAULT '{}', virtual_machine TEXT NOT NULL DEFAULT '{}', observed_at TEXT NOT NULL, PRIMARY KEY(load_id,node_id))`,
		`CREATE TABLE IF NOT EXISTS load_replica_members(parent_load_id TEXT NOT NULL, ordinal INTEGER NOT NULL, load_id TEXT NOT NULL UNIQUE, service_id TEXT NOT NULL, updated_at TEXT NOT NULL, PRIMARY KEY(parent_load_id,ordinal))`,
		`CREATE TABLE IF NOT EXISTS entity_ingresses(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, name TEXT NOT NULL, hostname TEXT NOT NULL DEFAULT '', path_prefix TEXT NOT NULL, target_capability TEXT NOT NULL, tls_mode TEXT NOT NULL, enabled INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS remote_load_commands(id TEXT PRIMARY KEY, source_node_id TEXT NOT NULL, target_node_id TEXT NOT NULL, load_id TEXT NOT NULL, guest_computer_id TEXT NOT NULL DEFAULT '', service_id TEXT NOT NULL, package_id TEXT NOT NULL DEFAULT '', engine_id TEXT NOT NULL, placement_revision INTEGER NOT NULL, desired_status TEXT NOT NULL, approval_id TEXT NOT NULL DEFAULT '', idempotency_key TEXT NOT NULL UNIQUE, status TEXT NOT NULL, accepted_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS remote_load_log_nonces(nonce TEXT PRIMARY KEY, source_node_id TEXT NOT NULL, load_id TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS worker_handoffs(id TEXT PRIMARY KEY, request_id TEXT NOT NULL, idempotency_key TEXT NOT NULL UNIQUE, worker_id TEXT NOT NULL, package_id TEXT NOT NULL, source_node_id TEXT NOT NULL, target_node_id TEXT NOT NULL, pocket_id TEXT NOT NULL DEFAULT '', item_id TEXT NOT NULL DEFAULT '', approval_id TEXT NOT NULL DEFAULT '', mode TEXT NOT NULL, stage TEXT NOT NULL, target_load_id TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT '', retryable INTEGER NOT NULL DEFAULT 0, checkpoint TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS link_bindings(pocket_id TEXT NOT NULL, item_id TEXT NOT NULL, computer_node_id TEXT NOT NULL, package_id TEXT NOT NULL, context_id TEXT NOT NULL, link_node_id TEXT NOT NULL, capabilities TEXT NOT NULL DEFAULT '[]', status TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, approved_at TEXT, rejected_at TEXT, released_at TEXT, PRIMARY KEY(pocket_id,item_id))`,
		`CREATE TABLE IF NOT EXISTS link_commands(id TEXT PRIMARY KEY, pocket_id TEXT NOT NULL, item_id TEXT NOT NULL, load_id TEXT NOT NULL, context_id TEXT NOT NULL, link_node_id TEXT NOT NULL, capability TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL, expires_at TEXT NOT NULL, result TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS operations(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, kind TEXT NOT NULL, subject TEXT NOT NULL, status TEXT NOT NULL, message TEXT NOT NULL DEFAULT '', result TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS audit_entries(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, resource_id TEXT NOT NULL DEFAULT '', details TEXT NOT NULL DEFAULT '{}', occurred_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_accounts_lookup ON account_links(adapter_id,provider,provider_account_id,status)`,
		`CREATE INDEX IF NOT EXISTS idx_bindings_account ON account_bindings(account_link_id,status)`,
		`CREATE INDEX IF NOT EXISTS idx_deliveries_work ON deliveries(status,next_attempt_at)`,
		`CREATE INDEX IF NOT EXISTS idx_peer_gateway_receipts_expiry ON peer_gateway_receipts(expires_at)`,
		`INSERT OR IGNORE INTO schema_migrations(version) VALUES(1)`,
	}
	for _, statement := range statements {
		if _, err := c.db.Exec(statement); err != nil {
			return fmt.Errorf("migrate control plane: %w", err)
		}
	}
	for _, column := range []struct{ name, definition string }{{"account_link_id", "TEXT NOT NULL DEFAULT ''"}, {"provider_event_id", "TEXT NOT NULL DEFAULT ''"}, {"logical_key", "TEXT NOT NULL DEFAULT ''"}} {
		if err := c.ensureColumn("channel_events", column.name, column.definition); err != nil {
			return err
		}
	}
	if err := c.ensureColumn("entities", "coordinator_node_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	for _, column := range []struct{ name, definition string }{
		{"recovery_secret_cipher", "BLOB NOT NULL DEFAULT X''"},
		{"recovery_secret_nonce", "BLOB NOT NULL DEFAULT X''"},
	} {
		if err := c.ensureColumn("entity_security", column.name, column.definition); err != nil {
			return err
		}
	}
	for _, column := range []struct{ name, definition string }{
		{"adapter_id", "TEXT NOT NULL DEFAULT ''"},
		{"provider_account_id", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := c.ensureColumn("account_bindings", column.name, column.definition); err != nil {
			return err
		}
	}
	for _, column := range []struct{ name, definition string }{
		{"content_id", "TEXT NOT NULL DEFAULT ''"},
		{"adapter_id", "TEXT NOT NULL DEFAULT ''"},
		{"provider_event_id", "TEXT NOT NULL DEFAULT ''"},
		{"payload_cid", "TEXT NOT NULL DEFAULT ''"},
		{"body", "TEXT NOT NULL DEFAULT '{}'"},
	} {
		if err := c.ensureColumn("event_observations", column.name, column.definition); err != nil {
			return err
		}
	}
	if err := c.ensureColumn("deliveries", "content_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := c.ensureColumn("host_runtime_inventories", "display", "TEXT NOT NULL DEFAULT '{}'"); err != nil {
		return err
	}
	if err := c.ensureColumn("host_runtime_inventories", "environment", "TEXT NOT NULL DEFAULT '{}'"); err != nil {
		return err
	}
	for _, column := range []string{"packages", "workers", "containers", "packets", "relations", "installations"} {
		if err := c.ensureColumn("host_runtime_inventories", column, "TEXT NOT NULL DEFAULT '[]'"); err != nil {
			return err
		}
	}
	if err := c.ensureColumn("remote_load_commands", "approval_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := c.ensureColumn("remote_load_commands", "guest_computer_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := c.ensureColumn("load_placements", "guest_computer_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := c.ensureColumn("load_placements", "pocket_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := c.ensureColumn("load_placements", "package_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := c.ensureColumn("remote_load_commands", "package_id", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := c.ensureColumn("route_leases", "hostname", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	for _, column := range []struct{ name, definition string }{
		{"load_id", "TEXT NOT NULL DEFAULT ''"},
		{"pocket_id", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := c.ensureColumn("remote_load_commands", column.name, column.definition); err != nil {
			return err
		}
	}
	for _, column := range []struct{ name, definition string }{
		{"pocket_id", "TEXT NOT NULL DEFAULT ''"},
		{"item_id", "TEXT NOT NULL DEFAULT ''"},
		{"approval_id", "TEXT NOT NULL DEFAULT ''"},
		{"checkpoint", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := c.ensureColumn("worker_handoffs", column.name, column.definition); err != nil {
			return err
		}
	}
	for _, table := range []string{"load_grants", "load_approvals"} {
		for _, column := range []struct{ name, definition string }{
			{"load_id", "TEXT NOT NULL DEFAULT ''"},
			{"pocket_id", "TEXT NOT NULL DEFAULT ''"},
		} {
			if err := c.ensureColumn(table, column.name, column.definition); err != nil {
				return err
			}
		}
	}
	for _, table := range []string{"grants", "load_grants"} {
		if err := c.ensureColumn(table, "revoked_at", "TEXT"); err != nil {
			return err
		}
	}
	for _, column := range []struct{ name, definition string }{
		{"pocket_id", "TEXT NOT NULL DEFAULT ''"},
		{"item_id", "TEXT NOT NULL DEFAULT ''"},
		{"kind", "TEXT NOT NULL DEFAULT ''"},
		{"builder_package_id", "TEXT NOT NULL DEFAULT ''"},
		{"instance_count", "INTEGER NOT NULL DEFAULT 0"},
		{"process", "TEXT NOT NULL DEFAULT '{}'"},
		{"virtual_machine", "TEXT NOT NULL DEFAULT '{}'"},
	} {
		if err := c.ensureColumn("load_observations", column.name, column.definition); err != nil {
			return err
		}
	}
	_, _ = c.db.Exec(`UPDATE channel_events SET logical_key=id WHERE logical_key=''`)
	_, _ = c.db.Exec(`UPDATE event_observations SET content_id=event_id WHERE content_id=''`)
	_, _ = c.db.Exec(`UPDATE deliveries SET content_id=event_id WHERE content_id=''`)
	if _, err := c.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_channel_events_logical_key ON channel_events(logical_key)`); err != nil {
		return err
	}
	if _, err := c.db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_account_links_logical_identity ON account_links(entity_id,provider,provider_account_id)`); err != nil {
		return fmt.Errorf("logical provider account migration requires resolving duplicate adapter accounts: %w", err)
	}
	_, _ = c.db.Exec(`DROP INDEX IF EXISTS idx_observation_provider_alias`)
	if _, err := c.db.Exec(`CREATE INDEX IF NOT EXISTS idx_observation_provider_alias_lookup ON event_observations(binding_id,adapter_id,provider_event_id) WHERE provider_event_id<>''`); err != nil {
		return err
	}
	if _, err := c.db.Exec(`INSERT OR IGNORE INTO schema_migrations(version) VALUES(2)`); err != nil {
		return err
	}
	_, _ = c.db.Exec(`UPDATE deliveries SET status=?,last_error='recovered after runtime restart',next_attempt_at=NULL WHERE status=?`, DeliveryQueued, DeliveryDelivering)
	return nil
}

func (c *ControlPlane) ensureColumn(table, name, definition string) error {
	rows, err := c.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid int
		var column, columnType string
		var notNull, pk int
		var defaultValue any
		if err := rows.Scan(&cid, &column, &columnType, &notNull, &defaultValue, &pk); err != nil {
			rows.Close()
			return err
		}
		if column == name {
			found = true
		}
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = c.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + name + ` ` + definition)
	return err
}

func (c *ControlPlane) ImportLegacyGraph(nodes map[string]NodeRecord, events []ControlEvent) error {
	entities := map[string]bool{}
	for _, node := range nodes {
		if node.EntityID != "" {
			entities[node.EntityID] = true
		}
	}
	if len(entities) > 1 {
		return errors.New("legacy state contains nodes from multiple entities")
	}
	var existingEntities int
	if err := c.db.QueryRow(`SELECT COUNT(DISTINCT entity_id) FROM graph_nodes WHERE entity_id<>''`).Scan(&existingEntities); err != nil {
		return err
	}
	if existingEntities > 1 {
		return errors.New("legacy state contains nodes from multiple entities")
	}
	for entityID := range entities {
		var configured string
		err := c.db.QueryRow(`SELECT id FROM entities LIMIT 1`).Scan(&configured)
		if err == nil && configured != entityID {
			return errors.New("legacy node entity does not match the configured authority")
		}
		if errors.Is(err, sql.ErrNoRows) {
			now := timeText(c.now())
			if _, err = c.db.Exec(`INSERT INTO entities(id,display_name,coordinator_node_id,status,created_at,updated_at) VALUES(?,?,?,?,?,?)`, entityID, entityID, "", EntityActive, now, now); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, node := range nodes {
		if _, err = tx.Exec(`INSERT OR IGNORE INTO graph_nodes(node_id,body,entity_id) VALUES(?,?,?)`, node.NodeID, jsonText(node), node.EntityID); err != nil {
			return err
		}
	}
	for _, event := range events {
		if _, err = tx.Exec(`INSERT OR IGNORE INTO graph_control_events(id,body) VALUES(?,?)`, event.ID, jsonText(event)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c *ControlPlane) LoadGraph() (map[string]NodeRecord, []ControlEvent, error) {
	nodes := map[string]NodeRecord{}
	rows, err := c.db.Query(`SELECT body FROM graph_nodes`)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var body string
		var node NodeRecord
		if err = rows.Scan(&body); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if err = json.Unmarshal([]byte(body), &node); err != nil {
			rows.Close()
			return nil, nil, err
		}
		node = normalizePersistedNode(node)
		nodes[node.NodeID] = node
	}
	if err = rows.Close(); err != nil {
		return nil, nil, err
	}
	rows, err = c.db.Query(`SELECT body FROM graph_control_events ORDER BY id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var events []ControlEvent
	for rows.Next() {
		var body string
		var event ControlEvent
		if err = rows.Scan(&body); err != nil {
			return nil, nil, err
		}
		if err = json.Unmarshal([]byte(body), &event); err != nil {
			return nil, nil, err
		}
		event = normalizePersistedControlEvent(event)
		events = append(events, event)
	}
	return nodes, events, rows.Err()
}

func (c *ControlPlane) SyncGraph(nodes map[string]NodeRecord, events []ControlEvent) error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, node := range nodes {
		if _, err = tx.Exec(`INSERT INTO graph_nodes(node_id,body,entity_id) VALUES(?,?,?) ON CONFLICT(node_id) DO UPDATE SET body=excluded.body,entity_id=excluded.entity_id`, node.NodeID, jsonText(node), node.EntityID); err != nil {
			return err
		}
	}
	for _, event := range events {
		if _, err = tx.Exec(`INSERT OR IGNORE INTO graph_control_events(id,body) VALUES(?,?)`, event.ID, jsonText(event)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func routingID(prefix string) string {
	var raw [12]byte
	_, _ = rand.Read(raw[:])
	return prefix + "_" + base64.RawURLEncoding.EncodeToString(raw[:])
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
func defaultEnabled(v *bool) bool { return v == nil || *v }
func timeText(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
func nullableTimeText(t *time.Time) any {
	if t == nil {
		return nil
	}
	return timeText(*t)
}
func parseTime(v string) time.Time { t, _ := time.Parse(time.RFC3339Nano, v); return t }
func parseNullableTime(v sql.NullString) *time.Time {
	if !v.Valid {
		return nil
	}
	t := parseTime(v.String)
	return &t
}
func jsonText(v any) string { payload, _ := json.Marshal(v); return string(payload) }

func (c *ControlPlane) identityRepository() packagekernel.IdentityStore {
	if c.identityStore != nil {
		return c.identityStore
	}
	return &sqliteIdentityStore{db: c.db}
}

func (c *ControlPlane) entityID() (string, error) {
	entity, err := c.identityRepository().GetEntity()
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrControlPlaneNotConfigured
	}
	if err != nil {
		return "", err
	}
	return entity.ID, nil
}

func (c *ControlPlane) GetEntity() (Entity, error) {
	v, err := c.identityRepository().GetEntity()
	if errors.Is(err, sql.ErrNoRows) {
		return Entity{}, ErrControlPlaneNotConfigured
	}
	return v, err
}

func (c *ControlPlane) PutEntity(input EntityInput) (Entity, error) {
	input.ID, input.DisplayName = strings.TrimSpace(input.ID), strings.TrimSpace(input.DisplayName)
	if input.ID == "" || input.DisplayName == "" {
		return Entity{}, errors.New("id and displayName are required")
	}
	if input.CoordinatorNodeID != "" {
		node, ok := c.store.GetNode(input.CoordinatorNodeID)
		if !ok || node.EntityID != input.ID || !isMainPeer(node) {
			return Entity{}, errors.New("coordinator must be a Host Node's Main peer belonging to the Entity")
		}
	}
	existing, err := c.identityRepository().GetEntity()
	if err == nil && existing.ID != input.ID {
		return Entity{}, errors.New("this host is already authoritative for another entity")
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Entity{}, err
	}
	now := c.now()
	if _, err = c.identityRepository().PutEntity(Entity{ID: input.ID, DisplayName: input.DisplayName, CoordinatorNodeID: input.CoordinatorNodeID, Status: EntityActive, CreatedAt: now, UpdatedAt: now}); err != nil {
		return Entity{}, err
	}
	c.audit(input.ID, "ENTITY_UPDATED", input.ID, map[string]any{"displayName": input.DisplayName, "coordinatorNodeId": input.CoordinatorNodeID})
	c.control("ENTITY_UPDATED", input.ID, map[string]any{"displayName": input.DisplayName, "coordinatorNodeId": input.CoordinatorNodeID})
	return c.GetEntity()
}

func (c *ControlPlane) ListAccountLinks() ([]AccountLink, error) {
	return c.identityRepository().ListAccountLinks()
}

type rowScanner interface{ Scan(...any) error }

func scanAccount(row rowScanner) (AccountLink, error) {
	var v AccountLink
	var metadata, created, updated string
	err := row.Scan(&v.ID, &v.EntityID, &v.AdapterID, &v.Provider, &v.ProviderAccountID, &v.Label, &v.Status, &metadata, &created, &updated)
	_ = json.Unmarshal([]byte(metadata), &v.Metadata)
	v.CreatedAt, v.UpdatedAt = parseTime(created), parseTime(updated)
	return v, err
}

func (c *ControlPlane) UpsertAccount(input AccountLinkInput) (AccountLink, error) {
	entityID, err := c.entityID()
	if err != nil {
		return AccountLink{}, err
	}
	if strings.TrimSpace(input.Provider) == "" || strings.TrimSpace(input.ProviderAccountID) == "" {
		return AccountLink{}, errors.New("provider and providerAccountId are required")
	}
	if input.ID == "" {
		existing, existingErr := c.identityRepository().FindAccountLink(entityID, input.Provider, input.ProviderAccountID)
		if existingErr == nil {
			input.ID = existing.ID
			if input.AdapterID == "" {
				input.AdapterID = existing.AdapterID
			}
		} else if !errors.Is(existingErr, sql.ErrNoRows) {
			return AccountLink{}, existingErr
		} else {
			input.ID = routingID("acct")
		}
	}
	if input.Status == "" {
		input.Status = AccountActive
	}
	switch input.Status {
	case AccountPending, AccountActive, AccountDisabled:
	default:
		return AccountLink{}, errors.New("invalid account status")
	}
	now := c.now()
	value, err := c.identityRepository().PutAccountLink(AccountLink{ID: input.ID, EntityID: entityID, AdapterID: input.AdapterID, Provider: input.Provider, ProviderAccountID: input.ProviderAccountID, Label: input.Label, Status: input.Status, Metadata: input.Metadata, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		return AccountLink{}, err
	}
	c.audit(entityID, "ACCOUNT_LINK_UPDATED", input.ID, nil)
	c.control("ACCOUNT_LINK_UPDATED", entityID, map[string]any{"accountLinkId": input.ID})
	if value.Status == AccountActive {
		c.reprocessQuarantine(value)
	}
	return value, nil
}

func (c *ControlPlane) PatchAccount(id string, input AccountLinkInput) (AccountLink, error) {
	input.ID = id
	return c.UpsertAccount(input)
}

func (c *ControlPlane) ListAccountBindings(accountLinkID string) ([]AccountBinding, error) {
	return c.identityRepository().ListAccountBindings(accountLinkID)
}

func scanBinding(row rowScanner) (AccountBinding, error) {
	var value AccountBinding
	var capabilities, metadata, lastSeen, created, updated string
	err := row.Scan(&value.ID, &value.EntityID, &value.AccountLinkID, &value.NodeID, &value.AdapterID, &value.ProviderAccountID, &value.SessionRef, &capabilities, &value.Status, &value.Priority, &metadata, &lastSeen, &created, &updated)
	_ = json.Unmarshal([]byte(capabilities), &value.Capabilities)
	_ = json.Unmarshal([]byte(metadata), &value.Metadata)
	value.LastSeen, value.CreatedAt, value.UpdatedAt = parseTime(lastSeen), parseTime(created), parseTime(updated)
	return value, err
}

func (c *ControlPlane) UpsertAccountBinding(accountLinkID string, input AccountBindingInput) (AccountBinding, error) {
	entityID, err := c.entityID()
	if err != nil {
		return AccountBinding{}, err
	}
	account, accountErr := c.identityRepository().GetAccountLink(accountLinkID)
	if accountErr != nil || account.EntityID != entityID || account.Status == AccountDisabled {
		return AccountBinding{}, errors.New("account link not found")
	}
	defaultAdapter, canonicalProviderAccountID := account.AdapterID, account.ProviderAccountID
	if strings.TrimSpace(input.AdapterID) == "" {
		input.AdapterID = defaultAdapter
	}
	if strings.TrimSpace(input.AdapterID) == "" {
		return AccountBinding{}, errors.New("binding adapterId is required")
	}
	if strings.TrimSpace(input.ProviderAccountID) == "" {
		input.ProviderAccountID = canonicalProviderAccountID
	}
	node, ok := c.store.GetNode(input.NodeID)
	if !ok {
		return AccountBinding{}, ErrNodeNotFound
	}
	if node.EntityID != entityID {
		return AccountBinding{}, errors.New("binding node does not belong to the entity")
	}
	if !isControlTrustedPeer(node) {
		return AccountBinding{}, ErrNodeNotTrusted
	}
	if len(input.Capabilities) == 0 {
		return AccountBinding{}, errors.New("binding capabilities are required")
	}
	if input.Status == "" {
		input.Status = BindingOnline
	}
	switch input.Status {
	case BindingOnline, BindingOffline, BindingDegraded, BindingDisabled:
	default:
		return AccountBinding{}, errors.New("invalid binding status")
	}
	if input.ID == "" {
		input.ID = routingID("binding")
	}
	now := c.now()
	value, err := c.identityRepository().PutAccountBinding(AccountBinding{ID: input.ID, EntityID: entityID, AccountLinkID: accountLinkID, NodeID: input.NodeID, AdapterID: input.AdapterID, ProviderAccountID: input.ProviderAccountID, SessionRef: input.SessionRef, Capabilities: input.Capabilities, Status: input.Status, Priority: input.Priority, Metadata: input.Metadata, LastSeen: now, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		return AccountBinding{}, err
	}
	c.audit(entityID, "ACCOUNT_BINDING_UPDATED", value.ID, map[string]any{"accountLinkId": accountLinkID, "nodeId": input.NodeID})
	c.control("ACCOUNT_BINDING_UPDATED", entityID, map[string]any{
		"bindingId": value.ID, "accountLinkId": value.AccountLinkID,
		"nodeId": value.NodeID, "status": value.Status,
	})
	c.reprocessQuarantine(account)
	return value, nil
}

func (c *ControlPlane) reprocessQuarantine(account AccountLink) {
	items, err := c.eventRepository().ListQuarantinedEvents()
	if err != nil {
		return
	}
	for _, item := range items {
		if item.ResolvedAt != nil || item.Event.Provider != account.Provider {
			continue
		}
		event := item.Event
		if event.AccountBindingID != "" {
			binding, bindingErr := c.identityRepository().GetAccountBinding(event.AccountBindingID)
			if bindingErr != nil || binding.AccountLinkID != account.ID || binding.AdapterID != event.AdapterID || binding.Status == BindingDisabled {
				continue
			}
		} else if event.SourceNodeID != "" {
			if event.ProviderAccountID != account.ProviderAccountID {
				continue
			}
			if _, bindingErr := c.identityRepository().FindActiveAccountBinding(account.ID, event.SourceNodeID, event.AdapterID); bindingErr != nil {
				continue
			}
		} else if event.ProviderAccountID != account.ProviderAccountID {
			continue
		}
		if c.routeEvent(event, true) == nil {
			_ = c.eventRepository().ResolveQuarantinedEvent(event.ID, c.now())
		}
	}
}

func (c *ControlPlane) ListEndpoints(nodeID string) ([]NodeEndpoint, error) {
	return c.nodeEndpointRepository().ListNodeEndpoints(nodeID)
}

func (c *ControlPlane) UpsertEndpoint(nodeID string, input NodeEndpointInput) (NodeEndpoint, error) {
	node, ok := c.store.GetNode(nodeID)
	if !ok {
		return NodeEndpoint{}, ErrNodeNotFound
	}
	if !isControlTrustedPeer(node) {
		return NodeEndpoint{}, ErrNodeNotTrusted
	}
	entityID, entityErr := c.entityID()
	if entityErr != nil {
		return NodeEndpoint{}, entityErr
	}
	if node.EntityID != entityID {
		return NodeEndpoint{}, errors.New("node does not belong to the authoritative entity")
	}
	if strings.TrimSpace(input.Capability) == "" {
		return NodeEndpoint{}, errors.New("capability is required")
	}
	if err := validateEndpointURL(input.URL, node.Placement); err != nil {
		return NodeEndpoint{}, err
	}
	if input.ID == "" {
		input.ID = routingID("ep")
	}
	enabled := defaultEnabled(input.Enabled)
	now := c.now()
	if err := c.nodeEndpointRepository().PutNodeEndpoint(NodeEndpoint{ID: input.ID, NodeID: nodeID, Capability: input.Capability, URL: input.URL, Enabled: enabled, CreatedAt: now, UpdatedAt: now}); err != nil {
		return NodeEndpoint{}, err
	}
	c.audit(node.EntityID, "NODE_ENDPOINT_UPDATED", input.ID, map[string]any{"nodeId": nodeID, "capability": input.Capability})
	c.control("NODE_ENDPOINT_UPDATED", node.EntityID, map[string]any{"endpointId": input.ID, "nodeId": nodeID})
	return c.nodeEndpointRepository().GetNodeEndpoint(input.ID)
}

func validateEndpointURL(raw string, placement NodePlacement) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return errors.New("valid endpoint URL is required")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("endpoint URL cannot contain credentials, query, or fragment")
	}
	if u.Scheme == nodeControlEndpointScheme {
		if _, err := nodeControlEndpointAddress(raw); err != nil {
			return err
		}
		return nil
	}
	if placement == NodePlacementRemote && u.Scheme != "https" {
		return errors.New("remote endpoints require https")
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme != "http" {
		return errors.New("endpoint URL must use http or https")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Hostname() == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		return nil
	}
	return errors.New("device http endpoints must use a loopback or private address")
}

func (c *ControlPlane) ListGrants() ([]Grant, error) {
	return c.authorizationRepository().ListGrants()
}
func scanGrant(row rowScanner) (Grant, error) {
	var v Grant
	var events, fields, created, updated string
	var revoked sql.NullString
	var enabled int
	err := row.Scan(&v.ID, &v.EntityID, &v.Name, &v.AccountLinkID, &events, &fields, &v.Approval, &enabled, &revoked, &created, &updated)
	_ = json.Unmarshal([]byte(events), &v.EventTypes)
	_ = json.Unmarshal([]byte(fields), &v.AllowedFields)
	v.Enabled = enabled != 0
	v.RevokedAt = parseNullableTime(revoked)
	v.CreatedAt, v.UpdatedAt = parseTime(created), parseTime(updated)
	return v, err
}
func (c *ControlPlane) UpsertGrant(input GrantInput) (Grant, error) {
	entityID, err := c.entityID()
	if err != nil {
		return Grant{}, err
	}
	input.ID = strings.TrimSpace(input.ID)
	input.AccountLinkID = strings.TrimSpace(input.AccountLinkID)
	account, accountErr := c.identityRepository().GetAccountLink(input.AccountLinkID)
	if accountErr != nil && !errors.Is(accountErr, sql.ErrNoRows) {
		return Grant{}, accountErr
	}
	if input.ID == "" {
		input.ID = routingID("grant")
	}
	now := c.now()
	var existing *Grant
	if current, existingErr := c.authorizationRepository().GetGrant(input.ID); existingErr == nil {
		existing = &current
	} else if !errors.Is(existingErr, sql.ErrNoRows) {
		return Grant{}, existingErr
	}
	value, err := packagekernel.BuildAccountGrant(input, entityID, input.ID, account, existing, now)
	if err != nil {
		return Grant{}, err
	}
	value, err = c.applyGrant(value)
	if err != nil {
		return Grant{}, err
	}
	c.audit(entityID, "GRANT_UPDATED", value.ID, nil)
	c.control("GRANT_UPDATED", entityID, map[string]any{"grantId": value.ID})
	return value, nil
}

func (c *ControlPlane) SetGrantEnabled(id string, enabled bool) (Grant, error) {
	return c.updateGrantPermission(id, enabled, false)
}

func (c *ControlPlane) RevokeGrant(id string) (Grant, error) {
	return c.updateGrantPermission(id, false, true)
}

func (c *ControlPlane) updateGrantPermission(id string, enabled, revoke bool) (Grant, error) {
	entityID, err := c.entityID()
	if err != nil {
		return Grant{}, err
	}
	value, err := c.authorizationRepository().GetGrant(strings.TrimSpace(id))
	if err != nil {
		return Grant{}, err
	}
	if value.EntityID != entityID {
		return Grant{}, errors.New("permission belongs to another Entity")
	}
	if value.RevokedAt != nil {
		if revoke {
			return value, nil
		}
		return Grant{}, errors.New("revoked permission cannot be changed")
	}
	value, status, err := packagekernel.ChangeAccountGrantStatus(value, entityID, enabled, revoke, c.now())
	if err != nil {
		return Grant{}, err
	}
	value, err = c.applyGrant(value)
	if err != nil {
		return Grant{}, err
	}
	c.audit(entityID, "GRANT_STATUS_UPDATED", value.ID, map[string]any{"status": status})
	c.control("GRANT_UPDATED", entityID, map[string]any{"grantId": value.ID, "status": status})
	return value, nil
}

// applyGrant preserves revocation as a monotonic security decision, including
// when a newer replicated record was produced before another peer observed the
// revocation.
func (c *ControlPlane) applyGrant(value Grant) (Grant, error) {
	var existing *Grant
	current, err := c.authorizationRepository().GetGrant(value.ID)
	if err == nil {
		existing = &current
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Grant{}, err
	}
	merged, persist := packagekernel.MergeAccountGrant(existing, value)
	if !persist {
		return merged, nil
	}
	return c.authorizationRepository().PutGrant(merged)
}

func (c *ControlPlane) ListRoutes() ([]Route, error) {
	return c.authorizationRepository().ListRoutes()
}
func scanRoute(row rowScanner) (Route, error) {
	var v Route
	var enabled int
	var created, updated string
	err := row.Scan(&v.ID, &v.EntityID, &v.Name, &v.AccountLinkID, &v.EventType, &v.GrantID, &v.TargetCapability, &v.TargetPlacement, &v.PreferredNodeID, &enabled, &created, &updated)
	v.Enabled = enabled != 0
	v.CreatedAt, v.UpdatedAt = parseTime(created), parseTime(updated)
	return v, err
}
func (c *ControlPlane) UpsertRoute(input RouteInput) (Route, error) {
	entityID, err := c.entityID()
	if err != nil {
		return Route{}, err
	}
	input.ID = strings.TrimSpace(input.ID)
	input.GrantID = strings.TrimSpace(input.GrantID)
	grant, grantErr := c.authorizationRepository().GetGrant(input.GrantID)
	if grantErr != nil && !errors.Is(grantErr, sql.ErrNoRows) {
		return Route{}, grantErr
	}
	if input.ID == "" {
		input.ID = routingID("route")
	}
	now := c.now()
	var existing *Route
	if current, existingErr := c.authorizationRepository().GetRoute(input.ID); existingErr == nil {
		existing = &current
	} else if !errors.Is(existingErr, sql.ErrNoRows) {
		return Route{}, existingErr
	}
	value, err := packagekernel.BuildEventRoute(input, entityID, input.ID, grant, existing, now)
	if err != nil {
		return Route{}, err
	}
	value, err = c.authorizationRepository().PutRoute(value)
	if err != nil {
		return Route{}, err
	}
	c.audit(entityID, "ROUTE_UPDATED", value.ID, nil)
	c.control("ROUTE_UPDATED", entityID, map[string]any{"routeId": value.ID})
	return value, nil
}

func (c *ControlPlane) RouteEvent(event ChannelEvent) error { return c.routeEvent(event, true) }
func (c *ControlPlane) routeEvent(event ChannelEvent, replicate bool) error {
	entityID, err := c.entityID()
	if err != nil {
		return c.quarantine(event, "entity_not_configured")
	}
	var account *AccountLink
	var binding *AccountBinding
	if event.AccountBindingID != "" {
		if value, bindingErr := c.identityRepository().GetAccountBinding(event.AccountBindingID); bindingErr == nil {
			binding = &value
			if linked, accountErr := c.identityRepository().GetAccountLink(value.AccountLinkID); accountErr == nil {
				account = &linked
			}
		}
	} else {
		linked, accountErr := c.identityRepository().FindAccountLink(entityID, event.Provider, event.ProviderAccountID)
		if accountErr != nil && !errors.Is(accountErr, sql.ErrNoRows) {
			return accountErr
		}
		if accountErr == nil {
			account = &linked
			if event.SourceNodeID != "" {
				if value, bindingErr := c.identityRepository().FindActiveAccountBinding(linked.ID, event.SourceNodeID, event.AdapterID); bindingErr == nil {
					binding = &value
				}
			}
		}
	}
	admission, err := packagekernel.DecideEventSourceAdmission(packagekernel.EventSourceAdmissionRequest{
		EntityID: entityID, Event: event, Account: account, Binding: binding,
	})
	if err != nil {
		return err
	}
	if admission.QuarantineReason != "" {
		return c.quarantine(event, admission.QuarantineReason)
	}
	event = admission.Event
	accountValue := admission.Account
	bindingID := admission.BindingID
	identity := packagekernel.IdentifyEvent(entityID, accountValue, event)
	event.ContentID = identity.ContentID
	event.PayloadCID = identity.PayloadID
	c.store.annotateEventIdentity(event.ID, event.ContentID, event.PayloadCID)
	canonicalInserted, err := c.eventRepository().AppendCanonicalEvent(CanonicalEvent{ContentID: event.ContentID, EntityID: entityID, AccountLinkID: accountValue.ID, Identity: identity.Document, Event: event, IdentityStrength: identity.Strength, FirstObservedAt: event.ReceivedAt})
	if err != nil {
		return err
	}
	_, err = c.eventRepository().AppendEventObservation(EventObservation{ID: event.ID, ContentID: event.ContentID, BindingID: bindingID, NodeID: event.SourceNodeID, AdapterID: event.AdapterID, ProviderEventID: event.ProviderEventID, PayloadCID: event.PayloadCID, Event: event, ObservedAt: c.now()})
	if err != nil {
		return err
	}
	// Keep the original channel-event table populated for existing local readers
	// while canonical_events becomes the routing identity boundary.
	_, _ = c.eventRepository().AppendChannelEvent(event, accountValue.ID)
	if replicate {
		c.recordReplicationValue("CHANNEL_EVENT", event.ID, entityID, event)
	}
	if !canonicalInserted {
		return nil
	}
	candidates, err := c.authorizationRepository().ListEventRouteCandidates(entityID, accountValue.ID)
	if err != nil {
		return err
	}
	plans, err := packagekernel.PlanEventDeliveries(packagekernel.EventRoutingRequest{EntityID: entityID, Account: accountValue, Event: event, Candidates: candidates, Now: c.now()})
	if err != nil {
		return err
	}
	for _, plan := range plans {
		envelopeJSON, _ := json.Marshal(plan.Envelope)
		created := plan.Envelope.CreatedAt
		createdInserted, execErr := c.deliveryRepository().CreateDelivery(Delivery{ID: plan.DeliveryID, EntityID: plan.EntityID, EventID: plan.EventID, ContentID: plan.ContentID, RouteID: plan.RouteID, GrantID: plan.GrantID, TargetCapability: plan.TargetCapability, Status: plan.Status, Envelope: envelopeJSON, IdempotencyKey: plan.IdempotencyKey, CreatedAt: created, UpdatedAt: created})
		err = execErr
		if err != nil {
			return err
		}
		if createdInserted {
			c.audit(entityID, "DELIVERY_CREATED", plan.DeliveryID, map[string]any{"routeId": plan.RouteID, "status": plan.Status})
			c.control("DELIVERY_STATUS_CHANGED", entityID, map[string]any{"deliveryId": plan.DeliveryID, "status": plan.Status})
		}
	}
	c.Wake()
	return nil
}

func (c *ControlPlane) quarantine(event ChannelEvent, reason string) error {
	_, err := c.eventRepository().PutQuarantinedEvent(QuarantinedEvent{Event: event, Reason: reason, CreatedAt: c.now()})
	return err
}

func (c *ControlPlane) ListQuarantine() ([]QuarantinedEvent, error) {
	return c.eventRepository().ListQuarantinedEvents()
}
func (c *ControlPlane) LinkQuarantined(eventID string, input AccountLinkInput) (AccountLink, error) {
	quarantined, err := c.eventRepository().GetUnresolvedQuarantinedEvent(eventID)
	if err != nil {
		return AccountLink{}, ErrRoutingResourceNotFound
	}
	account, err := c.UpsertAccount(input)
	if err != nil {
		return account, err
	}
	now := c.now()
	if err = c.eventRepository().ResolveQuarantinedEvent(eventID, now); err != nil {
		return account, err
	}
	return account, c.RouteEvent(quarantined.Event)
}

func (c *ControlPlane) ListDeliveries() ([]Delivery, error) {
	return c.deliveryRepository().ListDeliveries()
}

func (c *ControlPlane) ListCanonicalEvents(limit int) ([]CanonicalEvent, error) {
	return c.eventRepository().ListCanonicalEvents(limit)
}

func (c *ControlPlane) GetCanonicalEvent(contentID string) (CanonicalEvent, []EventObservation, error) {
	value, err := c.eventRepository().GetCanonicalEvent(contentID)
	if errors.Is(err, sql.ErrNoRows) {
		return value, nil, ErrRoutingResourceNotFound
	}
	if err != nil {
		return value, nil, err
	}
	observations, err := c.eventRepository().ListEventObservations(contentID)
	return value, observations, err
}

func scanCanonicalEvent(row rowScanner) (CanonicalEvent, error) {
	var value CanonicalEvent
	var identity, event, observed string
	err := row.Scan(&value.ContentID, &value.EntityID, &value.AccountLinkID, &identity, &event, &value.IdentityStrength, &observed)
	_ = json.Unmarshal([]byte(identity), &value.Identity)
	_ = json.Unmarshal([]byte(event), &value.Event)
	value.FirstObservedAt = parseTime(observed)
	return value, err
}

const deliverySelect = `SELECT id,entity_id,event_id,content_id,route_id,grant_id,target_capability,selected_node_id,endpoint_id,status,envelope,idempotency_key,attempt_count,next_attempt_at,last_status_code,last_error,approved_at,rejected_at,delivered_at,created_at,updated_at FROM deliveries`

func scanDelivery(row rowScanner) (Delivery, error) {
	var v Delivery
	var next, approved, rejected, delivered sql.NullString
	var created, updated string
	err := row.Scan(&v.ID, &v.EntityID, &v.EventID, &v.ContentID, &v.RouteID, &v.GrantID, &v.TargetCapability, &v.SelectedNodeID, &v.EndpointID, &v.Status, &v.Envelope, &v.IdempotencyKey, &v.AttemptCount, &next, &v.LastStatusCode, &v.LastError, &approved, &rejected, &delivered, &created, &updated)
	v.NextAttemptAt = parseNullableTime(next)
	v.ApprovedAt = parseNullableTime(approved)
	v.RejectedAt = parseNullableTime(rejected)
	v.DeliveredAt = parseNullableTime(delivered)
	v.CreatedAt, v.UpdatedAt = parseTime(created), parseTime(updated)
	return v, err
}
func (c *ControlPlane) GetDelivery(id string) (Delivery, error) {
	v, err := c.deliveryRepository().GetDelivery(id)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrRoutingResourceNotFound
	}
	return v, err
}
func (c *ControlPlane) transitionDelivery(id, action string) (Delivery, error) {
	current, err := c.GetDelivery(id)
	if err != nil {
		return current, err
	}
	value, err := packagekernel.ApplyDeliveryAction(current, packagekernel.DeliveryAction(action), c.now())
	if err != nil {
		return current, err
	}
	if err := c.deliveryRepository().UpsertDelivery(value); err != nil {
		return current, err
	}
	c.audit(value.EntityID, "DELIVERY_"+strings.ToUpper(action), id, nil)
	c.control("DELIVERY_STATUS_CHANGED", value.EntityID, map[string]any{"deliveryId": id, "action": action})
	c.Wake()
	return c.GetDelivery(id)
}
func (c *ControlPlane) ApproveDelivery(id string) (Delivery, error) {
	return c.transitionDelivery(id, "approve")
}
func (c *ControlPlane) RejectDelivery(id string) (Delivery, error) {
	return c.transitionDelivery(id, "reject")
}
func (c *ControlPlane) RetryDelivery(id string) (Delivery, error) {
	return c.transitionDelivery(id, "retry")
}

func (c *ControlPlane) ListAudit() ([]AuditEntry, error) {
	entity, err := c.GetEntity()
	if errors.Is(err, ErrControlPlaneNotConfigured) {
		return c.auditRepository().ListAuditEntries("", 500)
	}
	if err != nil {
		return nil, err
	}
	owned, err := c.auditRepository().ListAuditEntries(entity.ID, 500)
	if err != nil {
		return nil, err
	}
	// Local observation starts before ownership and remains part of this
	// Computer's history after the Entity claims it.
	local, err := c.auditRepository().ListAuditEntries("", 500)
	if err != nil {
		return nil, err
	}
	values := append(owned, local...)
	sort.Slice(values, func(i, j int) bool { return values[i].OccurredAt.After(values[j].OccurredAt) })
	if len(values) > 500 {
		values = values[:500]
	}
	return values, nil
}
func (c *ControlPlane) audit(entityID, kind, resourceID string, details map[string]any) error {
	service, err := packagekernel.NewAuditService(c.auditRepository())
	if err != nil {
		return err
	}
	_, _, err = service.Record(packagekernel.AuditEntry{
		ID: routingID("audit"), EntityID: entityID, Kind: kind,
		ResourceID: resourceID, Details: details, OccurredAt: c.now(),
	})
	return err
}
func (c *ControlPlane) control(kind, entityID string, payload map[string]any) {
	if c.store == nil {
		return
	}
	event, selected, err := packagekernel.PlanControlEvent(ControlEvent{
		EntityID: entityID, Kind: ControlEventKind(kind), Payload: payload, OccurredAt: c.now(),
	})
	if err != nil || !selected {
		return
	}
	c.store.mu.Lock()
	c.store.appendControlEventLocked(event)
	persistErr := c.store.persistLocked()
	c.store.mu.Unlock()
	if persistErr != nil {
		return
	}
	c.recordReplicationSnapshot(string(event.Kind), event.EntityID, event.Payload)
}

// PublishWorkerEvents persists safe facts emitted by a Worker Package as
// control-plane events. Entity and node placement are assigned here, after
// the event crosses the Package boundary; a Worker cannot claim authority for
// another Entity or Node.
func (c *ControlPlane) PublishWorkerEvents(nodeID string, events []workerprotocol.Event) error {
	if c == nil || len(events) == 0 {
		return nil
	}
	if c.store == nil {
		return ErrControlPlaneNotConfigured
	}
	entity, err := c.GetEntity()
	if err != nil {
		return err
	}
	if strings.TrimSpace(nodeID) == "" && c.store != nil {
		if identity, identityErr := c.store.LocalIdentity(); identityErr == nil {
			nodeID = identity.NodeID
		}
	}
	for _, event := range events {
		if err := event.Validate(); err != nil {
			return err
		}
		candidate := ControlEvent{
			EntityID: entity.ID, NodeID: nodeID, Kind: ControlEventWorkerEvent,
			OccurredAt: event.OccurredAt,
			Payload: map[string]any{
				"schema":     workerprotocol.Version,
				"eventId":    event.ID,
				"type":       event.Type,
				"packageId":  event.PackageID,
				"workerId":   event.WorkerID,
				"loadId":     event.LoadID,
				"status":     event.Status,
				"nodeId":     nodeID,
				"occurredAt": event.OccurredAt,
			},
		}
		planned, selected, err := packagekernel.PlanControlEvent(candidate)
		if err != nil {
			return err
		}
		if !selected {
			return fmt.Errorf("kernel does not select %s control events", ControlEventWorkerEvent)
		}
		c.store.mu.Lock()
		if c.workerEventRecordedLocked(event.ID, event.PackageID, event.WorkerID) {
			c.store.mu.Unlock()
			continue
		}
		c.store.appendControlEventLocked(planned)
		persistErr := c.store.persistLocked()
		c.store.mu.Unlock()
		if persistErr != nil {
			return persistErr
		}
		c.audit(entity.ID, string(ControlEventWorkerEvent), event.ID, planned.Payload)
		c.recordReplicationSnapshot(string(ControlEventWorkerEvent), entity.ID, planned.Payload)
	}
	return nil
}

// workerEventRecordedLocked must be called while c.store.mu is held. Keeping
// the duplicate check and append under the same lock makes retries from
// concurrent reconciliation workers idempotent as well as persistent.
func (c *ControlPlane) workerEventRecordedLocked(eventID, packageID, workerID string) bool {
	for _, recorded := range c.store.control {
		if recorded.Kind != ControlEventWorkerEvent || recorded.Payload == nil {
			continue
		}
		if stringValue(recorded.Payload["eventId"]) == eventID &&
			stringValue(recorded.Payload["packageId"]) == packageID &&
			stringValue(recorded.Payload["workerId"]) == workerID {
			return true
		}
	}
	return false
}

func (c *ControlPlane) StartWorker() { go c.worker(); go c.replicationWorker() }
func (c *ControlPlane) Wake() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}
func (c *ControlPlane) worker() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-ticker.C:
		case <-c.wake:
		}
		for {
			worked, _ := c.deliverNext(context.Background())
			if !worked {
				break
			}
		}
	}
}
func (c *ControlPlane) deliverNext(ctx context.Context) (bool, error) {
	entity, entityErr := c.GetEntity()
	if entityErr != nil {
		return false, entityErr
	}
	if entity.CoordinatorNodeID == "" {
		hostCount := 0
		for _, node := range c.store.ListNodes() {
			if isControlTrustedRuntimePeer(node, entity.ID) {
				hostCount++
			}
		}
		if hostCount > 1 {
			return false, nil
		}
	} else {
		identity, identityErr := c.store.LocalIdentity()
		if identityErr != nil {
			return false, identityErr
		}
		if identity.NodeID != entity.CoordinatorNodeID {
			return false, nil
		}
	}
	now := c.now()
	delivery, claimed, err := c.deliveryRepository().ClaimNextDelivery(now)
	if err != nil {
		return false, err
	}
	if !claimed {
		return false, nil
	}
	if acquired, leaseErr := c.acquireExecutionLease(delivery); leaseErr != nil {
		return true, leaseErr
	} else if !acquired {
		delivery, err = packagekernel.DeferDeliveryForLease(delivery, "execution lease held by another host", c.now())
		if err != nil {
			return true, err
		}
		if err := c.deliveryRepository().UpsertDelivery(delivery); err != nil {
			return true, err
		}
		c.control("DELIVERY_STATUS_CHANGED", delivery.EntityID, map[string]any{"deliveryId": delivery.ID, "status": DeliveryRetryWait})
		return true, nil
	}
	endpoint, node, err := c.selectEndpoint(delivery)
	if err != nil {
		delivery, policyErr := packagekernel.MarkDeliveryWaitingTarget(delivery, err.Error(), c.now())
		if policyErr != nil {
			return true, policyErr
		}
		if persistErr := c.deliveryRepository().UpsertDelivery(delivery); persistErr != nil {
			return true, persistErr
		}
		c.audit(delivery.EntityID, "DELIVERY_WAITING_TARGET", delivery.ID, map[string]any{"error": err.Error()})
		c.control("DELIVERY_STATUS_CHANGED", delivery.EntityID, map[string]any{"deliveryId": delivery.ID, "status": DeliveryWaitingTarget})
		return true, nil
	}
	return true, c.sendDelivery(ctx, delivery, endpoint, node)
}

func (c *ControlPlane) acquireExecutionLease(delivery Delivery) (bool, error) {
	route, err := c.authorizationRepository().GetRoute(delivery.RouteID)
	if err != nil {
		return false, err
	}
	accountLinkID := route.AccountLinkID
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return false, err
	}
	now := c.now()
	expires := now.Add(2 * time.Minute)
	token := routingID("lease")
	acquired, err := c.executionLeaseRepository().ClaimExecutionLease(packagekernel.ExecutionLease{ActionKey: delivery.IdempotencyKey, AccountLinkID: accountLinkID, HolderNodeID: identity.NodeID, Token: token, ExpiresAt: expires, UpdatedAt: now}, now)
	if err != nil {
		return false, err
	}
	if acquired {
		c.audit(delivery.EntityID, "EXECUTION_LEASE_CLAIMED", delivery.ID, map[string]any{"accountLinkId": accountLinkID, "holderNodeId": identity.NodeID, "expiresAt": expires})
		c.recordReplicationValue("EXECUTION_LEASE_CLAIMED", delivery.IdempotencyKey, delivery.EntityID, map[string]any{"accountLinkId": accountLinkID, "holderNodeId": identity.NodeID, "token": token, "expiresAt": timeText(expires)})
		return true, nil
	}
	return false, nil
}

func (c *ControlPlane) selectEndpoint(delivery Delivery) (NodeEndpoint, NodeRecord, error) {
	route, err := c.authorizationRepository().GetRoute(delivery.RouteID)
	if err != nil {
		return NodeEndpoint{}, NodeRecord{}, err
	}
	nodes := c.store.ListNodes()
	bindings, _ := c.ListAccountBindings(route.AccountLinkID)
	endpoints := []NodeEndpoint{}
	for _, node := range nodes {
		rows, e := c.ListEndpoints(node.NodeID)
		if e != nil {
			continue
		}
		endpoints = append(endpoints, rows...)
	}
	selection, err := packagekernel.SelectDeliveryEndpoint(packagekernel.DeliveryEndpointSelectionRequest{
		Delivery: delivery, Route: route, Nodes: nodes, Bindings: bindings, Endpoints: endpoints,
	})
	if err != nil {
		return NodeEndpoint{}, NodeRecord{}, err
	}
	return selection.Endpoint, selection.Node, nil
}

func (c *ControlPlane) sendDelivery(ctx context.Context, delivery Delivery, endpoint NodeEndpoint, node NodeRecord) error {
	identity, err := c.store.localIdentityForSigning()
	if err != nil {
		return c.finishAttempt(delivery, endpoint, node, 0, "delivery signing identity is unavailable", true)
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil {
		return c.finishAttempt(delivery, endpoint, node, 0, "decode signing identity", false)
	}
	signature := ed25519.Sign(ed25519.PrivateKey(privateKey), delivery.Envelope)
	request := deliveryprotocol.NewSendRequest(
		delivery.ID, endpoint.URL, delivery.ID, delivery.EntityID, identity.NodeID,
		base64.RawStdEncoding.EncodeToString(signature), delivery.IdempotencyKey, delivery.Envelope,
	)
	if err := request.Validate(); err != nil {
		return c.finishAttempt(delivery, endpoint, node, 0, "delivery request is invalid", false)
	}
	executor, fallback := c.eventDeliveryExecutorSnapshot()
	if executor != nil {
		response, executionErr := executor.DeliverEvent(ctx, request)
		if executionErr == nil {
			return c.finishDeliveryResponse(delivery, endpoint, node, request, response)
		}
		if !errors.Is(executionErr, ErrEventDeliveryPackageUnavailable) || !fallback {
			message, retryable := deliveryExecutorFailure(executionErr)
			return c.finishAttempt(delivery, endpoint, node, 0, message, retryable)
		}
	}
	if !fallback {
		return c.finishAttempt(delivery, endpoint, node, 0, ErrEventDeliveryPackageUnavailable.Error(), false)
	}
	return c.finishDeliveryResponse(delivery, endpoint, node, request, c.sendDeliveryDirect(ctx, request))
}

// sendDeliveryDirect is intentionally limited to unconfigured development
// runtimes. Installed compositions use the selected event-consumer Worker so
// the network request is admitted and permitted at the Package boundary.
func (c *ControlPlane) sendDeliveryDirect(ctx context.Context, input deliveryprotocol.Request) deliveryprotocol.Response {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, input.Endpoint, bytes.NewReader(input.Envelope))
	if err != nil {
		return deliveryprotocol.NewResponse(input, false, 0, false, "delivery request could not be created")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Xallet-Delivery-ID", input.DeliveryID)
	request.Header.Set("X-Xallet-Entity-ID", input.EntityID)
	request.Header.Set("X-Xallet-Source-Node", input.SourceNodeID)
	request.Header.Set("X-Xallet-Signature", input.Signature)
	request.Header.Set("Idempotency-Key", input.IdempotencyKey)
	response, err := c.client.Do(request)
	if err != nil {
		return deliveryprotocol.NewResponse(input, false, 0, true, "delivery target is unavailable")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices {
		return deliveryprotocol.NewResponse(input, true, response.StatusCode, false, "delivery accepted")
	}
	retryable := response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= http.StatusInternalServerError
	return deliveryprotocol.NewResponse(input, false, response.StatusCode, retryable, fmt.Sprintf("delivery target returned HTTP %d", response.StatusCode))
}

func (c *ControlPlane) finishDeliveryResponse(delivery Delivery, endpoint NodeEndpoint, node NodeRecord, request deliveryprotocol.Request, response deliveryprotocol.Response) error {
	if err := response.Validate(request); err != nil {
		return c.finishAttempt(delivery, endpoint, node, 0, "HTTP delivery Worker returned an invalid response", true)
	}
	if response.Accepted {
		return c.finishSuccess(delivery, endpoint, node, response.StatusCode)
	}
	return c.finishAttempt(delivery, endpoint, node, response.StatusCode, response.Message, response.Retryable)
}

func deliveryExecutorFailure(err error) (string, bool) {
	switch {
	case errors.Is(err, ErrEventDeliveryPackageUnavailable):
		return ErrEventDeliveryPackageUnavailable.Error(), false
	case errors.Is(err, ErrHostCapabilityDenied), errors.Is(err, ErrHostCapabilityBrokerUnavailable):
		return "HTTP delivery was denied by Host policy", false
	default:
		return "HTTP delivery Worker Package failed", true
	}
}
func (c *ControlPlane) finishSuccess(d Delivery, ep NodeEndpoint, node NodeRecord, status int) error {
	now := c.now()
	updated, err := packagekernel.ApplyDeliveryExecutionOutcome(d, packagekernel.DeliveryExecutionOutcome{
		Accepted: true, NodeID: node.NodeID, EndpointID: ep.ID, StatusCode: status, Now: now,
	})
	if err != nil {
		return err
	}
	if err := c.deliveryRepository().UpsertDelivery(updated); err != nil {
		return err
	}
	_ = c.nodeEndpointRepository().UpdateNodeEndpointStatus(ep.ID, status, "", now, now)
	c.audit(updated.EntityID, "DELIVERY_DELIVERED", updated.ID, map[string]any{"nodeId": node.NodeID, "statusCode": status})
	c.control("DELIVERY_STATUS_CHANGED", updated.EntityID, map[string]any{"deliveryId": updated.ID, "status": DeliveryDelivered})
	return nil
}
func (c *ControlPlane) finishAttempt(d Delivery, ep NodeEndpoint, node NodeRecord, status int, message string, retryable bool) error {
	now := c.now()
	updated, err := packagekernel.ApplyDeliveryExecutionOutcome(d, packagekernel.DeliveryExecutionOutcome{
		NodeID: node.NodeID, EndpointID: ep.ID, StatusCode: status,
		Message: message, Retryable: retryable, Now: now,
	})
	if err != nil {
		return err
	}
	if err := c.deliveryRepository().UpsertDelivery(updated); err != nil {
		return err
	}
	_ = c.nodeEndpointRepository().UpdateNodeEndpointStatus(ep.ID, status, message, now, now)
	c.audit(updated.EntityID, "DELIVERY_ATTEMPT_FAILED", updated.ID, map[string]any{"attempt": updated.AttemptCount, "retryable": retryable, "error": message})
	c.control("DELIVERY_STATUS_CHANGED", updated.EntityID, map[string]any{"deliveryId": updated.ID, "status": updated.Status})
	return nil
}

func (s *Store) localIdentityForSigning() (LocalNodeIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	identity, err := s.ensureLocalIdentityLocked()
	if err != nil {
		return LocalNodeIdentity{}, err
	}
	if err := s.persistLocked(); err != nil {
		return LocalNodeIdentity{}, err
	}
	return identity, nil
}
