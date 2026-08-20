package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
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

	_ "modernc.org/sqlite"
)

var (
	ErrControlPlaneNotConfigured = errors.New("entity control plane is not configured")
	ErrRoutingResourceNotFound   = errors.New("routing resource not found")
	ErrInvalidDeliveryTransition = errors.New("invalid delivery transition")
)

type ControlPlane struct {
	db     *sql.DB
	now    func() time.Time
	client *http.Client
	wake   chan struct{}
	stop   chan struct{}
	once   sync.Once
	store  *Store
}

func OpenControlPlane(statePath string, store *Store) (*ControlPlane, error) {
	path := filepath.Join(filepath.Dir(statePath), "control.db")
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
	cp := &ControlPlane{db: db, now: func() time.Time { return time.Now().UTC() }, wake: make(chan struct{}, 1), stop: make(chan struct{}), store: store}
	cp.client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if err := cp.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return cp, nil
}

func (c *ControlPlane) Close() error {
	c.once.Do(func() { close(c.stop) })
	return c.db.Close()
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
		`CREATE TABLE IF NOT EXISTS entity_seeds(entity_id TEXT PRIMARY KEY, schema TEXT NOT NULL, word_encoding TEXT NOT NULL, word_count INTEGER NOT NULL, derivation TEXT NOT NULL, entity_public_key TEXT NOT NULL, owner_public_key TEXT NOT NULL, fingerprint TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS identity_passkeys(id TEXT PRIMARY KEY, identity_id TEXT NOT NULL, label TEXT NOT NULL, credential BLOB NOT NULL, created_at TEXT NOT NULL, last_used_at TEXT, disabled_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS identity_passkey_ceremonies(id TEXT PRIMARY KEY, identity_id TEXT NOT NULL, purpose TEXT NOT NULL, session BLOB NOT NULL, expires_at TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS identity_sessions(id TEXT PRIMARY KEY, identity_id TEXT NOT NULL, token_hash BLOB NOT NULL UNIQUE, expires_at TEXT NOT NULL, created_at TEXT NOT NULL, last_used_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS account_links(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, adapter_id TEXT NOT NULL, provider TEXT NOT NULL, provider_account_id TEXT NOT NULL, label TEXT NOT NULL, status TEXT NOT NULL, metadata TEXT NOT NULL DEFAULT '{}', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(entity_id,adapter_id,provider,provider_account_id))`,
		`CREATE TABLE IF NOT EXISTS account_bindings(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, account_link_id TEXT NOT NULL, node_id TEXT NOT NULL, adapter_id TEXT NOT NULL DEFAULT '', provider_account_id TEXT NOT NULL DEFAULT '', session_ref TEXT NOT NULL DEFAULT '', capabilities TEXT NOT NULL, status TEXT NOT NULL, priority INTEGER NOT NULL DEFAULT 0, metadata TEXT NOT NULL DEFAULT '{}', last_seen TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(account_link_id,node_id,session_ref))`,
		`CREATE TABLE IF NOT EXISTS node_endpoints(id TEXT PRIMARY KEY, node_id TEXT NOT NULL, capability TEXT NOT NULL, url TEXT NOT NULL, enabled INTEGER NOT NULL, last_status_code INTEGER NOT NULL DEFAULT 0, last_error TEXT NOT NULL DEFAULT '', last_attempt_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(node_id,capability,url))`,
		`CREATE TABLE IF NOT EXISTS grants(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, name TEXT NOT NULL, account_link_id TEXT NOT NULL, event_types TEXT NOT NULL, allowed_fields TEXT NOT NULL, approval TEXT NOT NULL, enabled INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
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
		`CREATE TABLE IF NOT EXISTS host_runtime_inventories(node_id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, environment TEXT NOT NULL DEFAULT '{}', engines TEXT NOT NULL, observed_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_placements(load_id TEXT PRIMARY KEY, pocket_id TEXT NOT NULL DEFAULT '', service_id TEXT NOT NULL, entity_id TEXT NOT NULL, target_node_id TEXT NOT NULL, guest_computer_id TEXT NOT NULL DEFAULT '', engine_id TEXT NOT NULL, revision INTEGER NOT NULL, status TEXT NOT NULL, reason TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS route_leases(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, pocket_id TEXT NOT NULL, route_key TEXT NOT NULL, source_node_id TEXT NOT NULL, target_node_id TEXT NOT NULL, network TEXT NOT NULL DEFAULT '', from_service TEXT NOT NULL, to_service TEXT NOT NULL, endpoint TEXT NOT NULL, hostname TEXT NOT NULL DEFAULT '', protocol TEXT NOT NULL, visibility TEXT NOT NULL DEFAULT '', gateway_port INTEGER NOT NULL DEFAULT 0, backend_ports TEXT NOT NULL DEFAULT '[]', revision INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL, expires_at TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, UNIQUE(pocket_id,route_key))`,
		// A local receipt makes the signed XNI gateway request one-time within
		// its validity window. It intentionally records no request path, query,
		// headers, or body.
		`CREATE TABLE IF NOT EXISTS peer_gateway_receipts(signature_hash TEXT PRIMARY KEY, source_node_id TEXT NOT NULL, route_lease_id TEXT NOT NULL, expires_at TEXT NOT NULL, accepted_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_grants(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, name TEXT NOT NULL, service_id TEXT NOT NULL, target_node_id TEXT NOT NULL DEFAULT '', actions TEXT NOT NULL, approval TEXT NOT NULL, enabled INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_approvals(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, grant_id TEXT NOT NULL, load_id TEXT NOT NULL, service_id TEXT NOT NULL, target_node_id TEXT NOT NULL, placement_revision INTEGER NOT NULL, action TEXT NOT NULL, status TEXT NOT NULL, requested_by_node_id TEXT NOT NULL, approved_by_node_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS load_observations(load_id TEXT NOT NULL, node_id TEXT NOT NULL, pocket_id TEXT NOT NULL DEFAULT '', item_id TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL DEFAULT '', service_id TEXT NOT NULL, entity_id TEXT NOT NULL, placement_revision INTEGER NOT NULL, desired_status TEXT NOT NULL, status TEXT NOT NULL, message TEXT NOT NULL DEFAULT '', health TEXT NOT NULL, instance_count INTEGER NOT NULL DEFAULT 0, process TEXT NOT NULL DEFAULT '{}', virtual_machine TEXT NOT NULL DEFAULT '{}', observed_at TEXT NOT NULL, PRIMARY KEY(load_id,node_id))`,
		`CREATE TABLE IF NOT EXISTS load_replica_members(parent_load_id TEXT NOT NULL, ordinal INTEGER NOT NULL, load_id TEXT NOT NULL UNIQUE, service_id TEXT NOT NULL, updated_at TEXT NOT NULL, PRIMARY KEY(parent_load_id,ordinal))`,
		`CREATE TABLE IF NOT EXISTS entity_ingresses(id TEXT PRIMARY KEY, entity_id TEXT NOT NULL, name TEXT NOT NULL, hostname TEXT NOT NULL DEFAULT '', path_prefix TEXT NOT NULL, target_capability TEXT NOT NULL, tls_mode TEXT NOT NULL, enabled INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS remote_load_commands(id TEXT PRIMARY KEY, source_node_id TEXT NOT NULL, target_node_id TEXT NOT NULL, load_id TEXT NOT NULL, guest_computer_id TEXT NOT NULL DEFAULT '', service_id TEXT NOT NULL, engine_id TEXT NOT NULL, placement_revision INTEGER NOT NULL, desired_status TEXT NOT NULL, approval_id TEXT NOT NULL DEFAULT '', idempotency_key TEXT NOT NULL UNIQUE, status TEXT NOT NULL, accepted_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS remote_load_log_nonces(nonce TEXT PRIMARY KEY, source_node_id TEXT NOT NULL, load_id TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS browser_bindings(pocket_id TEXT NOT NULL, item_id TEXT NOT NULL, computer_node_id TEXT NOT NULL, manager_id TEXT NOT NULL, context_id TEXT NOT NULL, link_node_id TEXT NOT NULL, capabilities TEXT NOT NULL DEFAULT '[]', status TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL, approved_at TEXT, rejected_at TEXT, released_at TEXT, PRIMARY KEY(pocket_id,item_id))`,
		`CREATE TABLE IF NOT EXISTS browser_inbox_commands(id TEXT PRIMARY KEY, pocket_id TEXT NOT NULL, item_id TEXT NOT NULL, load_id TEXT NOT NULL, context_id TEXT NOT NULL, link_node_id TEXT NOT NULL, capability TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL, expires_at TEXT NOT NULL, result TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT)`,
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
	if err := c.ensureColumn("host_runtime_inventories", "objects", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}
	for _, column := range []string{"managers", "packages"} {
		if err := c.ensureColumn("host_runtime_inventories", column, "TEXT NOT NULL DEFAULT '[]'"); err != nil {
			return err
		}
	}
	for _, column := range []struct{ name, definition string }{
		{"layers", "TEXT NOT NULL DEFAULT '[]'"},
		{"relations", "TEXT NOT NULL DEFAULT '[]'"},
	} {
		if err := c.ensureColumn("host_runtime_inventories", column.name, column.definition); err != nil {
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
	for _, column := range []struct{ name, definition string }{
		{"pocket_id", "TEXT NOT NULL DEFAULT ''"},
		{"item_id", "TEXT NOT NULL DEFAULT ''"},
		{"kind", "TEXT NOT NULL DEFAULT ''"},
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

func (c *ControlPlane) entityID() (string, error) {
	var id string
	err := c.db.QueryRow(`SELECT id FROM entities LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrControlPlaneNotConfigured
	}
	return id, err
}

func (c *ControlPlane) GetEntity() (Entity, error) {
	var v Entity
	var created, updated string
	err := c.db.QueryRow(`SELECT id,display_name,coordinator_node_id,status,created_at,updated_at FROM entities LIMIT 1`).Scan(&v.ID, &v.DisplayName, &v.CoordinatorNodeID, &v.Status, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrControlPlaneNotConfigured
	}
	v.CreatedAt, v.UpdatedAt = parseTime(created), parseTime(updated)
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
	var existing string
	err := c.db.QueryRow(`SELECT id FROM entities LIMIT 1`).Scan(&existing)
	if err == nil && existing != input.ID {
		return Entity{}, errors.New("this host is already authoritative for another entity")
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Entity{}, err
	}
	now := c.now()
	nowText := timeText(now)
	_, err = c.db.Exec(`INSERT INTO entities(id,display_name,coordinator_node_id,status,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET display_name=excluded.display_name,coordinator_node_id=excluded.coordinator_node_id,status=excluded.status,updated_at=excluded.updated_at`, input.ID, input.DisplayName, input.CoordinatorNodeID, EntityActive, nowText, nowText)
	if err != nil {
		return Entity{}, err
	}
	c.audit(input.ID, "ENTITY_UPDATED", input.ID, map[string]any{"displayName": input.DisplayName, "coordinatorNodeId": input.CoordinatorNodeID})
	c.control("ENTITY_UPDATED", input.ID, map[string]any{"displayName": input.DisplayName, "coordinatorNodeId": input.CoordinatorNodeID})
	return c.GetEntity()
}

func (c *ControlPlane) ListAccountLinks() ([]AccountLink, error) {
	rows, err := c.db.Query(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccountLink{}
	for rows.Next() {
		v, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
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
		var existingID, existingAdapter string
		existingErr := c.db.QueryRow(`SELECT id,adapter_id FROM account_links WHERE entity_id=? AND provider=? AND provider_account_id=?`, entityID, input.Provider, input.ProviderAccountID).Scan(&existingID, &existingAdapter)
		if existingErr == nil {
			input.ID = existingID
			if input.AdapterID == "" {
				input.AdapterID = existingAdapter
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
	now := timeText(c.now())
	_, err = c.db.Exec(`INSERT INTO account_links(id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET label=excluded.label,status=excluded.status,metadata=excluded.metadata,updated_at=excluded.updated_at`, input.ID, entityID, input.AdapterID, input.Provider, input.ProviderAccountID, input.Label, input.Status, jsonText(input.Metadata), now, now)
	if err != nil {
		return AccountLink{}, err
	}
	c.audit(entityID, "ACCOUNT_LINK_UPDATED", input.ID, nil)
	c.control("ACCOUNT_LINK_UPDATED", entityID, map[string]any{"accountLinkId": input.ID})
	value, scanErr := scanAccount(c.db.QueryRow(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links WHERE id=?`, input.ID))
	if scanErr == nil && value.Status == AccountActive {
		c.reprocessQuarantine(value)
	}
	return value, scanErr
}

func (c *ControlPlane) PatchAccount(id string, input AccountLinkInput) (AccountLink, error) {
	input.ID = id
	return c.UpsertAccount(input)
}

func (c *ControlPlane) ListAccountBindings(accountLinkID string) ([]AccountBinding, error) {
	rows, err := c.db.Query(`SELECT id,entity_id,account_link_id,node_id,adapter_id,provider_account_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at FROM account_bindings WHERE account_link_id=? ORDER BY priority DESC,created_at`, accountLinkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AccountBinding{}
	for rows.Next() {
		value, scanErr := scanBinding(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		out = append(out, value)
	}
	return out, rows.Err()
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
	var accountEntity, defaultAdapter, canonicalProviderAccountID string
	if err = c.db.QueryRow(`SELECT entity_id,adapter_id,provider_account_id FROM account_links WHERE id=? AND status<>?`, accountLinkID, AccountDisabled).Scan(&accountEntity, &defaultAdapter, &canonicalProviderAccountID); err != nil || accountEntity != entityID {
		return AccountBinding{}, errors.New("account link not found")
	}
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
	if node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted {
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
	now := timeText(c.now())
	_, err = c.db.Exec(`INSERT INTO account_bindings(id,entity_id,account_link_id,node_id,adapter_id,provider_account_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET node_id=excluded.node_id,adapter_id=excluded.adapter_id,provider_account_id=excluded.provider_account_id,session_ref=excluded.session_ref,capabilities=excluded.capabilities,status=excluded.status,priority=excluded.priority,metadata=excluded.metadata,last_seen=excluded.last_seen,updated_at=excluded.updated_at`, input.ID, entityID, accountLinkID, input.NodeID, input.AdapterID, input.ProviderAccountID, input.SessionRef, jsonText(input.Capabilities), input.Status, input.Priority, jsonText(input.Metadata), now, now, now)
	if err != nil {
		return AccountBinding{}, err
	}
	value, err := scanBinding(c.db.QueryRow(`SELECT id,entity_id,account_link_id,node_id,adapter_id,provider_account_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at FROM account_bindings WHERE id=?`, input.ID))
	if err == nil {
		c.audit(entityID, "ACCOUNT_BINDING_UPDATED", value.ID, map[string]any{"accountLinkId": accountLinkID, "nodeId": input.NodeID})
		c.control("ACCOUNT_BINDING_UPDATED", entityID, map[string]any{"binding": value})
		if account, accountErr := scanAccount(c.db.QueryRow(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links WHERE id=?`, accountLinkID)); accountErr == nil {
			c.reprocessQuarantine(account)
		}
	}
	return value, err
}

func (c *ControlPlane) reprocessQuarantine(account AccountLink) {
	rows, err := c.db.Query(`SELECT event_id,body FROM quarantined_events WHERE resolved_at IS NULL`)
	if err != nil {
		return
	}
	type pending struct{ id, body string }
	items := []pending{}
	for rows.Next() {
		var value pending
		if rows.Scan(&value.id, &value.body) == nil {
			items = append(items, value)
		}
	}
	rows.Close()
	for _, item := range items {
		var event ChannelEvent
		if json.Unmarshal([]byte(item.body), &event) != nil || event.Provider != account.Provider {
			continue
		}
		if event.AccountBindingID != "" {
			var count int
			_ = c.db.QueryRow(`SELECT COUNT(*) FROM account_bindings WHERE id=? AND account_link_id=? AND adapter_id=? AND status<>?`, event.AccountBindingID, account.ID, event.AdapterID, BindingDisabled).Scan(&count)
			if count == 0 {
				continue
			}
		} else if event.SourceNodeID != "" {
			if event.ProviderAccountID != account.ProviderAccountID {
				continue
			}
			var count int
			_ = c.db.QueryRow(`SELECT COUNT(*) FROM account_bindings WHERE account_link_id=? AND node_id=? AND adapter_id=? AND status IN (?,?)`, account.ID, event.SourceNodeID, event.AdapterID, BindingOnline, BindingDegraded).Scan(&count)
			if count == 0 {
				continue
			}
		} else if event.ProviderAccountID != account.ProviderAccountID {
			continue
		}
		if c.routeEvent(event, true) == nil {
			_, _ = c.db.Exec(`UPDATE quarantined_events SET resolved_at=? WHERE event_id=?`, timeText(c.now()), item.id)
		}
	}
}

func (c *ControlPlane) ListEndpoints(nodeID string) ([]NodeEndpoint, error) {
	rows, err := c.db.Query(`SELECT id,node_id,capability,url,enabled,last_status_code,last_error,last_attempt_at,created_at,updated_at FROM node_endpoints WHERE node_id=? ORDER BY capability`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NodeEndpoint{}
	for rows.Next() {
		v, e := scanEndpoint(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func scanEndpoint(row rowScanner) (NodeEndpoint, error) {
	var v NodeEndpoint
	var enabled int
	var attempted sql.NullString
	var created, updated string
	err := row.Scan(&v.ID, &v.NodeID, &v.Capability, &v.URL, &enabled, &v.LastStatusCode, &v.LastError, &attempted, &created, &updated)
	v.Enabled = enabled != 0
	v.LastAttemptAt = parseNullableTime(attempted)
	v.CreatedAt, v.UpdatedAt = parseTime(created), parseTime(updated)
	return v, err
}

func (c *ControlPlane) UpsertEndpoint(nodeID string, input NodeEndpointInput) (NodeEndpoint, error) {
	node, ok := c.store.GetNode(nodeID)
	if !ok {
		return NodeEndpoint{}, ErrNodeNotFound
	}
	if node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted {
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
	now := timeText(c.now())
	_, err := c.db.Exec(`INSERT INTO node_endpoints(id,node_id,capability,url,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET capability=excluded.capability,url=excluded.url,enabled=excluded.enabled,updated_at=excluded.updated_at`, input.ID, nodeID, input.Capability, input.URL, boolInt(enabled), now, now)
	if err != nil {
		return NodeEndpoint{}, err
	}
	c.audit(node.EntityID, "NODE_ENDPOINT_UPDATED", input.ID, map[string]any{"nodeId": nodeID, "capability": input.Capability})
	c.control("NODE_ENDPOINT_UPDATED", node.EntityID, map[string]any{"endpointId": input.ID, "nodeId": nodeID})
	return scanEndpoint(c.db.QueryRow(`SELECT id,node_id,capability,url,enabled,last_status_code,last_error,last_attempt_at,created_at,updated_at FROM node_endpoints WHERE id=?`, input.ID))
}

func validateEndpointURL(raw string, placement NodePlacement) error {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return errors.New("valid endpoint URL is required")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("endpoint URL cannot contain credentials, query, or fragment")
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
	rows, err := c.db.Query(`SELECT id,entity_id,name,account_link_id,event_types,allowed_fields,approval,enabled,created_at,updated_at FROM grants ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Grant{}
	for rows.Next() {
		v, e := scanGrant(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func scanGrant(row rowScanner) (Grant, error) {
	var v Grant
	var events, fields, created, updated string
	var enabled int
	err := row.Scan(&v.ID, &v.EntityID, &v.Name, &v.AccountLinkID, &events, &fields, &v.Approval, &enabled, &created, &updated)
	_ = json.Unmarshal([]byte(events), &v.EventTypes)
	_ = json.Unmarshal([]byte(fields), &v.AllowedFields)
	v.Enabled = enabled != 0
	v.CreatedAt, v.UpdatedAt = parseTime(created), parseTime(updated)
	return v, err
}
func (c *ControlPlane) UpsertGrant(input GrantInput) (Grant, error) {
	entityID, err := c.entityID()
	if err != nil {
		return Grant{}, err
	}
	if input.Name == "" || input.AccountLinkID == "" || len(input.EventTypes) == 0 || len(input.AllowedFields) == 0 {
		return Grant{}, errors.New("name, accountLinkId, eventTypes, and allowedFields are required")
	}
	var accountEntity string
	if err := c.db.QueryRow(`SELECT entity_id FROM account_links WHERE id=? AND status=?`, input.AccountLinkID, AccountActive).Scan(&accountEntity); err != nil || accountEntity != entityID {
		return Grant{}, errors.New("active account link not found")
	}
	if input.Approval != "" && input.Approval != ApprovalAutomatic && input.Approval != ApprovalEveryTime {
		return Grant{}, errors.New("approval must be automatic or every-time")
	}
	if input.Approval == "" {
		input.Approval = ApprovalEveryTime
	}
	if input.ID == "" {
		input.ID = routingID("grant")
	}
	now := timeText(c.now())
	_, err = c.db.Exec(`INSERT INTO grants(id,entity_id,name,account_link_id,event_types,allowed_fields,approval,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,account_link_id=excluded.account_link_id,event_types=excluded.event_types,allowed_fields=excluded.allowed_fields,approval=excluded.approval,enabled=excluded.enabled,updated_at=excluded.updated_at`, input.ID, entityID, input.Name, input.AccountLinkID, jsonText(input.EventTypes), jsonText(input.AllowedFields), input.Approval, boolInt(defaultEnabled(input.Enabled)), now, now)
	if err != nil {
		return Grant{}, err
	}
	c.audit(entityID, "GRANT_UPDATED", input.ID, nil)
	c.control("GRANT_UPDATED", entityID, map[string]any{"grantId": input.ID})
	return scanGrant(c.db.QueryRow(`SELECT id,entity_id,name,account_link_id,event_types,allowed_fields,approval,enabled,created_at,updated_at FROM grants WHERE id=?`, input.ID))
}

func (c *ControlPlane) ListRoutes() ([]Route, error) {
	rows, err := c.db.Query(`SELECT id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at FROM routes ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Route{}
	for rows.Next() {
		v, e := scanRoute(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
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
	if input.Name == "" || input.AccountLinkID == "" || input.GrantID == "" || input.TargetCapability == "" {
		return Route{}, errors.New("name, accountLinkId, grantId, and targetCapability are required")
	}
	if input.TargetPlacement != "" && input.TargetPlacement != NodePlacementDevice && input.TargetPlacement != NodePlacementRemote {
		return Route{}, errors.New("targetPlacement must be device or remote")
	}
	var grantAccount string
	err = c.db.QueryRow(`SELECT account_link_id FROM grants WHERE id=? AND entity_id=? AND enabled=1`, input.GrantID, entityID).Scan(&grantAccount)
	if err != nil {
		return Route{}, errors.New("active grant not found")
	}
	if grantAccount != input.AccountLinkID {
		return Route{}, errors.New("route and grant must use the same account")
	}
	if input.ID == "" {
		input.ID = routingID("route")
	}
	now := timeText(c.now())
	_, err = c.db.Exec(`INSERT INTO routes(id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,event_type=excluded.event_type,grant_id=excluded.grant_id,target_capability=excluded.target_capability,target_placement=excluded.target_placement,preferred_node_id=excluded.preferred_node_id,enabled=excluded.enabled,updated_at=excluded.updated_at`, input.ID, entityID, input.Name, input.AccountLinkID, input.EventType, input.GrantID, input.TargetCapability, input.TargetPlacement, input.PreferredNodeID, boolInt(defaultEnabled(input.Enabled)), now, now)
	if err != nil {
		return Route{}, err
	}
	c.audit(entityID, "ROUTE_UPDATED", input.ID, nil)
	c.control("ROUTE_UPDATED", entityID, map[string]any{"routeId": input.ID})
	return scanRoute(c.db.QueryRow(`SELECT id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at FROM routes WHERE id=?`, input.ID))
}

func (c *ControlPlane) RouteEvent(event ChannelEvent) error { return c.routeEvent(event, true) }
func (c *ControlPlane) routeEvent(event ChannelEvent, replicate bool) error {
	entityID, err := c.entityID()
	if err != nil {
		return c.quarantine(event, "entity_not_configured")
	}
	bindingID := event.AccountBindingID
	var account AccountLink
	if bindingID != "" {
		var bindingNode, bindingAdapter, bindingProviderAccountID string
		var bindingStatus AccountBindingStatus
		var metadata, created, updated string
		err = c.db.QueryRow(`SELECT a.id,a.entity_id,a.adapter_id,a.provider,a.provider_account_id,a.label,a.status,a.metadata,a.created_at,a.updated_at,b.node_id,b.adapter_id,b.provider_account_id,b.status FROM account_bindings b JOIN account_links a ON a.id=b.account_link_id WHERE b.id=? AND a.entity_id=? AND a.status=?`, bindingID, entityID, AccountActive).Scan(&account.ID, &account.EntityID, &account.AdapterID, &account.Provider, &account.ProviderAccountID, &account.Label, &account.Status, &metadata, &created, &updated, &bindingNode, &bindingAdapter, &bindingProviderAccountID, &bindingStatus)
		if err != nil || bindingStatus == BindingDisabled || bindingAdapter != event.AdapterID || account.Provider != event.Provider || event.ProviderAccountID != "" && bindingProviderAccountID != "" && bindingProviderAccountID != event.ProviderAccountID {
			return c.quarantine(event, "binding_not_linked")
		}
		_ = json.Unmarshal([]byte(metadata), &account.Metadata)
		account.CreatedAt, account.UpdatedAt = parseTime(created), parseTime(updated)
		if event.SourceNodeID != "" && event.SourceNodeID != bindingNode {
			return c.quarantine(event, "binding_node_mismatch")
		}
		event.SourceNodeID = bindingNode
	} else {
		account, err = scanAccount(c.db.QueryRow(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links WHERE entity_id=? AND provider=? AND provider_account_id=? AND status=?`, entityID, event.Provider, event.ProviderAccountID, AccountActive))
		if errors.Is(err, sql.ErrNoRows) {
			return c.quarantine(event, "account_not_linked")
		}
		if err != nil {
			return err
		}
	}
	if bindingID == "" && event.SourceNodeID != "" {
		err = c.db.QueryRow(`SELECT id FROM account_bindings WHERE account_link_id=? AND node_id=? AND adapter_id=? AND status IN (?,?) ORDER BY priority DESC LIMIT 1`, account.ID, event.SourceNodeID, event.AdapterID, BindingOnline, BindingDegraded).Scan(&bindingID)
		if err != nil {
			return c.quarantine(event, "binding_not_linked")
		}
		event.AccountBindingID = bindingID
	}
	identity := identifyEvent(entityID, account, event)
	event.ContentID = identity.ContentID
	event.PayloadCID = identity.PayloadID
	c.store.annotateEventIdentity(event.ID, event.ContentID, event.PayloadCID)
	result, err := c.db.Exec(`INSERT OR IGNORE INTO canonical_events(content_id,entity_id,account_link_id,identity_body,event_body,identity_strength,first_observed_at) VALUES(?,?,?,?,?,?,?)`, event.ContentID, entityID, account.ID, jsonText(identity.Document), jsonText(event), identity.Strength, timeText(event.ReceivedAt))
	if err != nil {
		return err
	}
	_, err = c.db.Exec(`INSERT OR IGNORE INTO event_observations(id,event_id,content_id,binding_id,node_id,adapter_id,provider_event_id,payload_cid,body,observed_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, event.ID, event.ContentID, event.ContentID, bindingID, event.SourceNodeID, event.AdapterID, event.ProviderEventID, event.PayloadCID, jsonText(event), timeText(c.now()))
	if err != nil {
		return err
	}
	// Keep the original channel-event table populated for existing local readers
	// while canonical_events becomes the routing identity boundary.
	_, _ = c.db.Exec(`INSERT OR IGNORE INTO channel_events(id,account_link_id,provider_event_id,logical_key,body,received_at) VALUES(?,?,?,?,?,?)`, event.ContentID, account.ID, event.ProviderEventID, event.ContentID, jsonText(event), timeText(event.ReceivedAt))
	if replicate {
		c.recordReplicationValue("CHANNEL_EVENT", event.ID, entityID, event)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil
	}
	rows, err := c.db.Query(`SELECT r.id,r.grant_id,r.target_capability,g.allowed_fields,g.approval FROM routes r JOIN grants g ON g.id=r.grant_id AND g.enabled=1 WHERE r.entity_id=? AND r.account_link_id=? AND r.enabled=1 AND (r.event_type='' OR r.event_type=?)`, entityID, account.ID, event.EventType)
	if err != nil {
		return err
	}
	type match struct {
		routeID, grantID, capability, fieldsRaw string
		approval                                ApprovalPolicy
	}
	var matches []match
	for rows.Next() {
		var value match
		if err := rows.Scan(&value.routeID, &value.grantID, &value.capability, &value.fieldsRaw, &value.approval); err != nil {
			rows.Close()
			return err
		}
		matches = append(matches, value)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, value := range matches {
		var fields []string
		_ = json.Unmarshal([]byte(value.fieldsRaw), &fields)
		if !grantAllowsEvent(c.db, value.grantID, event.EventType) {
			continue
		}
		payload := filterEvent(event, fields)
		sum := sha256.Sum256([]byte(event.ContentID + "\x00" + value.routeID))
		key := hex.EncodeToString(sum[:])
		deliveryID := "del_" + key[:24]
		created := c.now()
		envelope := DeliveryEnvelope{Version: "xallet-delivery-v2", DeliveryID: deliveryID, EntityID: entityID, EventID: event.ContentID, ContentID: event.ContentID, RouteID: value.routeID, Capability: value.capability, Payload: payload, CreatedAt: created}
		envelopeJSON, _ := json.Marshal(envelope)
		status := DeliveryQueued
		if value.approval == ApprovalEveryTime {
			status = DeliveryPendingApproval
		}
		result, execErr := c.db.Exec(`INSERT OR IGNORE INTO deliveries(id,entity_id,event_id,content_id,route_id,grant_id,target_capability,status,envelope,idempotency_key,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, deliveryID, entityID, event.ContentID, event.ContentID, value.routeID, value.grantID, value.capability, status, envelopeJSON, key, timeText(created), timeText(created))
		err = execErr
		if err != nil {
			return err
		}
		if affected, _ := result.RowsAffected(); affected == 1 {
			c.audit(entityID, "DELIVERY_CREATED", deliveryID, map[string]any{"routeId": value.routeID, "status": status})
			c.control("DELIVERY_STATUS_CHANGED", entityID, map[string]any{"deliveryId": deliveryID, "status": status})
		}
	}
	c.Wake()
	return nil
}

func grantAllowsEvent(db *sql.DB, id, eventType string) bool {
	var raw string
	if db.QueryRow(`SELECT event_types FROM grants WHERE id=?`, id).Scan(&raw) != nil {
		return false
	}
	var values []string
	_ = json.Unmarshal([]byte(raw), &values)
	for _, v := range values {
		if v == "*" || v == eventType {
			return true
		}
	}
	return false
}
func filterEvent(event ChannelEvent, fields []string) map[string]any {
	raw, _ := json.Marshal(event)
	var source map[string]any
	_ = json.Unmarshal(raw, &source)
	out := map[string]any{}
	for _, path := range fields {
		parts := strings.Split(path, ".")
		var value any = source
		ok := true
		for _, part := range parts {
			m, isMap := value.(map[string]any)
			if !isMap {
				ok = false
				break
			}
			value, ok = m[part]
			if !ok {
				break
			}
		}
		if ok {
			setNested(out, parts, value)
		}
	}
	return out
}
func setNested(root map[string]any, parts []string, value any) {
	current := root
	for _, part := range parts[:len(parts)-1] {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = map[string]any{}
			current[part] = next
		}
		current = next
	}
	current[parts[len(parts)-1]] = value
}
func (c *ControlPlane) quarantine(event ChannelEvent, reason string) error {
	_, err := c.db.Exec(`INSERT OR IGNORE INTO quarantined_events(event_id,body,reason,created_at) VALUES(?,?,?,?)`, event.ID, jsonText(event), reason, timeText(c.now()))
	return err
}

func (c *ControlPlane) ListQuarantine() ([]QuarantinedEvent, error) {
	rows, err := c.db.Query(`SELECT body,reason,created_at,resolved_at FROM quarantined_events ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QuarantinedEvent{}
	for rows.Next() {
		var body, created string
		var resolved sql.NullString
		var v QuarantinedEvent
		if err := rows.Scan(&body, &v.Reason, &created, &resolved); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(body), &v.Event)
		v.CreatedAt = parseTime(created)
		v.ResolvedAt = parseNullableTime(resolved)
		out = append(out, v)
	}
	return out, rows.Err()
}
func (c *ControlPlane) LinkQuarantined(eventID string, input AccountLinkInput) (AccountLink, error) {
	var body string
	if err := c.db.QueryRow(`SELECT body FROM quarantined_events WHERE event_id=? AND resolved_at IS NULL`, eventID).Scan(&body); err != nil {
		return AccountLink{}, ErrRoutingResourceNotFound
	}
	account, err := c.UpsertAccount(input)
	if err != nil {
		return account, err
	}
	now := c.now()
	_, err = c.db.Exec(`UPDATE quarantined_events SET resolved_at=? WHERE event_id=?`, timeText(now), eventID)
	if err != nil {
		return account, err
	}
	var event ChannelEvent
	_ = json.Unmarshal([]byte(body), &event)
	return account, c.RouteEvent(event)
}

func (c *ControlPlane) ListDeliveries() ([]Delivery, error) {
	rows, err := c.db.Query(deliverySelect + ` ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		v, e := scanDelivery(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (c *ControlPlane) ListCanonicalEvents(limit int) ([]CanonicalEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := c.db.Query(`SELECT content_id,entity_id,account_link_id,identity_body,event_body,identity_strength,first_observed_at FROM canonical_events ORDER BY first_observed_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []CanonicalEvent{}
	for rows.Next() {
		value, scanErr := scanCanonicalEvent(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (c *ControlPlane) GetCanonicalEvent(contentID string) (CanonicalEvent, []EventObservation, error) {
	value, err := scanCanonicalEvent(c.db.QueryRow(`SELECT content_id,entity_id,account_link_id,identity_body,event_body,identity_strength,first_observed_at FROM canonical_events WHERE content_id=?`, contentID))
	if errors.Is(err, sql.ErrNoRows) {
		return value, nil, ErrRoutingResourceNotFound
	}
	if err != nil {
		return value, nil, err
	}
	rows, err := c.db.Query(`SELECT id,content_id,binding_id,node_id,adapter_id,provider_event_id,payload_cid,body,observed_at FROM event_observations WHERE content_id=? ORDER BY observed_at`, contentID)
	if err != nil {
		return value, nil, err
	}
	defer rows.Close()
	observations := []EventObservation{}
	for rows.Next() {
		var observation EventObservation
		var body, observed string
		if err = rows.Scan(&observation.ID, &observation.ContentID, &observation.BindingID, &observation.NodeID, &observation.AdapterID, &observation.ProviderEventID, &observation.PayloadCID, &body, &observed); err != nil {
			return value, nil, err
		}
		_ = json.Unmarshal([]byte(body), &observation.Event)
		observation.ObservedAt = parseTime(observed)
		observations = append(observations, observation)
	}
	return value, observations, rows.Err()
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
	v, err := scanDelivery(c.db.QueryRow(deliverySelect+` WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrRoutingResourceNotFound
	}
	return v, err
}
func (c *ControlPlane) transitionDelivery(id, action string) (Delivery, error) {
	v, err := c.GetDelivery(id)
	if err != nil {
		return v, err
	}
	now := c.now()
	switch action {
	case "approve":
		if v.Status != DeliveryPendingApproval {
			return v, ErrInvalidDeliveryTransition
		}
		_, err = c.db.Exec(`UPDATE deliveries SET status=?,approved_at=?,next_attempt_at=NULL,updated_at=? WHERE id=?`, DeliveryQueued, timeText(now), timeText(now), id)
	case "reject":
		if v.Status != DeliveryPendingApproval {
			return v, ErrInvalidDeliveryTransition
		}
		_, err = c.db.Exec(`UPDATE deliveries SET status=?,rejected_at=?,updated_at=? WHERE id=?`, DeliveryRejected, timeText(now), timeText(now), id)
	case "retry":
		if v.Status != DeliveryFailed && v.Status != DeliveryWaitingTarget && v.Status != DeliveryRetryWait {
			return v, ErrInvalidDeliveryTransition
		}
		_, err = c.db.Exec(`UPDATE deliveries SET status=?,next_attempt_at=NULL,last_error='',updated_at=? WHERE id=?`, DeliveryQueued, timeText(now), id)
	}
	if err != nil {
		return v, err
	}
	c.audit(v.EntityID, "DELIVERY_"+strings.ToUpper(action), id, nil)
	c.control("DELIVERY_STATUS_CHANGED", v.EntityID, map[string]any{"deliveryId": id, "action": action})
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
	if err != nil {
		return nil, err
	}
	rows, err := c.db.Query(`SELECT id,entity_id,kind,resource_id,details,occurred_at FROM audit_entries WHERE entity_id=? ORDER BY occurred_at DESC LIMIT 500`, entity.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var v AuditEntry
		var details, occurred string
		if err := rows.Scan(&v.ID, &v.EntityID, &v.Kind, &v.ResourceID, &details, &occurred); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(details), &v.Details)
		v.OccurredAt = parseTime(occurred)
		out = append(out, v)
	}
	return out, rows.Err()
}
func (c *ControlPlane) audit(entityID, kind, resourceID string, details map[string]any) {
	_, _ = c.db.Exec(`INSERT INTO audit_entries(id,entity_id,kind,resource_id,details,occurred_at) VALUES(?,?,?,?,?,?)`, routingID("audit"), entityID, kind, resourceID, jsonText(details), timeText(c.now()))
}
func (c *ControlPlane) control(kind, entityID string, payload map[string]any) {
	if c.store == nil {
		return
	}
	c.store.mu.Lock()
	c.store.appendControlEventLocked(ControlEvent{EntityID: entityID, Kind: ControlEventKind(kind), Payload: payload, OccurredAt: c.now()})
	_ = c.store.persistLocked()
	c.store.mu.Unlock()
	c.recordReplicationSnapshot(kind, entityID, payload)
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
			if node.EntityID == entity.ID && isRuntimePeer(node) && (node.TrustLevel == NodeTrustPaired || node.TrustLevel == NodeTrustTrusted) {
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
	tx, err := c.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	row := tx.QueryRow(deliverySelect+` WHERE status=? OR (status=? AND (next_attempt_at IS NULL OR next_attempt_at<=?)) ORDER BY created_at LIMIT 1`, DeliveryQueued, DeliveryRetryWait, timeText(now))
	delivery, err := scanDelivery(row)
	if errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return false, nil
	}
	if err != nil {
		tx.Rollback()
		return false, err
	}
	result, err := tx.Exec(`UPDATE deliveries SET status=?,updated_at=? WHERE id=? AND status IN (?,?)`, DeliveryDelivering, timeText(now), delivery.ID, DeliveryQueued, DeliveryRetryWait)
	if err != nil {
		tx.Rollback()
		return false, err
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		tx.Rollback()
		return false, nil
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	if acquired, leaseErr := c.acquireExecutionLease(delivery); leaseErr != nil {
		return true, leaseErr
	} else if !acquired {
		retryAt := c.now().Add(5 * time.Second)
		_, _ = c.db.Exec(`UPDATE deliveries SET status=?,next_attempt_at=?,last_error='execution lease held by another host',updated_at=? WHERE id=?`, DeliveryRetryWait, timeText(retryAt), timeText(c.now()), delivery.ID)
		c.control("DELIVERY_STATUS_CHANGED", delivery.EntityID, map[string]any{"deliveryId": delivery.ID, "status": DeliveryRetryWait})
		return true, nil
	}
	endpoint, node, err := c.selectEndpoint(delivery)
	if err != nil {
		_, _ = c.db.Exec(`UPDATE deliveries SET status=?,last_error=?,updated_at=? WHERE id=?`, DeliveryWaitingTarget, err.Error(), timeText(c.now()), delivery.ID)
		c.audit(delivery.EntityID, "DELIVERY_WAITING_TARGET", delivery.ID, map[string]any{"error": err.Error()})
		c.control("DELIVERY_STATUS_CHANGED", delivery.EntityID, map[string]any{"deliveryId": delivery.ID, "status": DeliveryWaitingTarget})
		return true, nil
	}
	return true, c.sendDelivery(ctx, delivery, endpoint, node)
}

func (c *ControlPlane) acquireExecutionLease(delivery Delivery) (bool, error) {
	var accountLinkID string
	if err := c.db.QueryRow(`SELECT account_link_id FROM routes WHERE id=?`, delivery.RouteID).Scan(&accountLinkID); err != nil {
		return false, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return false, err
	}
	now := c.now()
	expires := now.Add(2 * time.Minute)
	token := routingID("lease")
	result, err := c.db.Exec(`INSERT INTO execution_leases(action_key,account_link_id,holder_node_id,token,expires_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(action_key) DO UPDATE SET holder_node_id=excluded.holder_node_id,token=excluded.token,expires_at=excluded.expires_at,updated_at=excluded.updated_at WHERE execution_leases.expires_at<=? OR execution_leases.holder_node_id=excluded.holder_node_id`, delivery.IdempotencyKey, accountLinkID, identity.NodeID, token, timeText(expires), timeText(now), timeText(now))
	if err != nil {
		return false, err
	}
	affected, _ := result.RowsAffected()
	if affected == 1 {
		c.audit(delivery.EntityID, "EXECUTION_LEASE_CLAIMED", delivery.ID, map[string]any{"accountLinkId": accountLinkID, "holderNodeId": identity.NodeID, "expiresAt": expires})
		c.recordReplicationValue("EXECUTION_LEASE_CLAIMED", delivery.IdempotencyKey, delivery.EntityID, map[string]any{"accountLinkId": accountLinkID, "holderNodeId": identity.NodeID, "token": token, "expiresAt": timeText(expires)})
		return true, nil
	}
	return false, nil
}

func (c *ControlPlane) selectEndpoint(delivery Delivery) (NodeEndpoint, NodeRecord, error) {
	var route Route
	var err error
	route, err = scanRoute(c.db.QueryRow(`SELECT id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at FROM routes WHERE id=?`, delivery.RouteID))
	if err != nil {
		return NodeEndpoint{}, NodeRecord{}, err
	}
	nodes := c.store.ListNodes()
	type candidate struct {
		endpoint        NodeEndpoint
		node            NodeRecord
		bindingPriority int
	}
	var candidates []candidate
	bindingPriorities := map[string]int{}
	bindings, _ := c.ListAccountBindings(route.AccountLinkID)
	bindingScoped := false
	for _, binding := range bindings {
		if binding.Status != BindingOnline && binding.Status != BindingDegraded {
			continue
		}
		for _, capability := range binding.Capabilities {
			if capability == delivery.TargetCapability {
				bindingScoped = true
				if binding.Priority > bindingPriorities[binding.NodeID] {
					bindingPriorities[binding.NodeID] = binding.Priority
				}
			}
		}
	}
	for _, node := range nodes {
		if node.EntityID != delivery.EntityID || (node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted) {
			continue
		}
		if route.PreferredNodeID != "" && node.NodeID != route.PreferredNodeID {
			continue
		}
		if route.TargetPlacement != "" && node.Placement != route.TargetPlacement {
			continue
		}
		if bindingScoped {
			if _, ok := bindingPriorities[node.NodeID]; !ok {
				continue
			}
		}
		rows, e := c.ListEndpoints(node.NodeID)
		if e != nil {
			continue
		}
		for _, ep := range rows {
			if ep.Enabled && ep.Capability == delivery.TargetCapability {
				candidates = append(candidates, candidate{ep, node, bindingPriorities[node.NodeID]})
			}
		}
	}
	if len(candidates) == 0 {
		return NodeEndpoint{}, NodeRecord{}, errors.New("no eligible node endpoint")
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.bindingPriority != b.bindingPriority {
			return a.bindingPriority > b.bindingPriority
		}
		if a.node.TrustLevel != b.node.TrustLevel {
			return a.node.TrustLevel == NodeTrustTrusted
		}
		if !a.node.LastSeen.Equal(b.node.LastSeen) {
			return a.node.LastSeen.After(b.node.LastSeen)
		}
		return a.node.NodeID < b.node.NodeID
	})
	return candidates[0].endpoint, candidates[0].node, nil
}

func (c *ControlPlane) sendDelivery(ctx context.Context, delivery Delivery, endpoint NodeEndpoint, node NodeRecord) error {
	identity, err := c.store.localIdentityForSigning()
	if err != nil {
		return c.finishAttempt(delivery, endpoint, node, 0, "load signing identity: "+err.Error(), true)
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil {
		return c.finishAttempt(delivery, endpoint, node, 0, "decode signing identity", false)
	}
	signature := ed25519.Sign(ed25519.PrivateKey(privateKey), delivery.Envelope)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(delivery.Envelope))
	if err != nil {
		return c.finishAttempt(delivery, endpoint, node, 0, err.Error(), false)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Xallet-Delivery-ID", delivery.ID)
	req.Header.Set("X-Xallet-Entity-ID", delivery.EntityID)
	req.Header.Set("X-Xallet-Source-Node", identity.NodeID)
	req.Header.Set("X-Xallet-Signature", base64.RawStdEncoding.EncodeToString(signature))
	req.Header.Set("Idempotency-Key", delivery.IdempotencyKey)
	response, err := c.client.Do(req)
	if err != nil {
		return c.finishAttempt(delivery, endpoint, node, 0, err.Error(), true)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	retry := response.StatusCode == http.StatusRequestTimeout || response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500
	message := strings.TrimSpace(string(body))
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		return c.finishSuccess(delivery, endpoint, node, response.StatusCode)
	}
	if message == "" {
		message = response.Status
	}
	return c.finishAttempt(delivery, endpoint, node, response.StatusCode, message, retry)
}
func (c *ControlPlane) finishSuccess(d Delivery, ep NodeEndpoint, node NodeRecord, status int) error {
	now := c.now()
	_, err := c.db.Exec(`UPDATE deliveries SET status=?,selected_node_id=?,endpoint_id=?,attempt_count=attempt_count+1,last_status_code=?,last_error='',delivered_at=?,updated_at=? WHERE id=?`, DeliveryDelivered, node.NodeID, ep.ID, status, timeText(now), timeText(now), d.ID)
	_, _ = c.db.Exec(`UPDATE node_endpoints SET last_status_code=?,last_error='',last_attempt_at=?,updated_at=? WHERE id=?`, status, timeText(now), timeText(now), ep.ID)
	c.audit(d.EntityID, "DELIVERY_DELIVERED", d.ID, map[string]any{"nodeId": node.NodeID, "statusCode": status})
	c.control("DELIVERY_STATUS_CHANGED", d.EntityID, map[string]any{"deliveryId": d.ID, "status": DeliveryDelivered})
	return err
}
func (c *ControlPlane) finishAttempt(d Delivery, ep NodeEndpoint, node NodeRecord, status int, message string, retryable bool) error {
	attempt := d.AttemptCount + 1
	now := c.now()
	nextStatus := DeliveryFailed
	var next *time.Time
	if retryable && attempt < 5 {
		delays := []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}
		value := now.Add(delays[attempt-1])
		next = &value
		nextStatus = DeliveryRetryWait
	}
	_, err := c.db.Exec(`UPDATE deliveries SET status=?,selected_node_id=?,endpoint_id=?,attempt_count=?,next_attempt_at=?,last_status_code=?,last_error=?,updated_at=? WHERE id=?`, nextStatus, node.NodeID, ep.ID, attempt, nullableTimeText(next), status, message, timeText(now), d.ID)
	_, _ = c.db.Exec(`UPDATE node_endpoints SET last_status_code=?,last_error=?,last_attempt_at=?,updated_at=? WHERE id=?`, status, message, timeText(now), timeText(now), ep.ID)
	c.audit(d.EntityID, "DELIVERY_ATTEMPT_FAILED", d.ID, map[string]any{"attempt": attempt, "retryable": retryable, "error": message})
	c.control("DELIVERY_STATUS_CHANGED", d.EntityID, map[string]any{"deliveryId": d.ID, "status": nextStatus})
	return err
}

func (s *Store) localIdentityForSigning() (LocalNodeIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureLocalIdentityLocked()
}
