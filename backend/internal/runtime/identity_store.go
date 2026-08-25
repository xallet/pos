package runtime

import (
	"database/sql"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteIdentityStore is the runtime adapter for Entity and provider-account
// persistence. It contains SQL mechanics only; ControlPlane retains policy
// checks, node trust checks, audit, and event publication.
type sqliteIdentityStore struct {
	db *sql.DB
}

var _ packagekernel.IdentityStore = (*sqliteIdentityStore)(nil)

func (s *sqliteIdentityStore) GetEntity() (packagekernel.Entity, error) {
	var value packagekernel.Entity
	var created, updated string
	err := s.db.QueryRow(`SELECT id,display_name,coordinator_node_id,status,created_at,updated_at FROM entities LIMIT 1`).Scan(&value.ID, &value.DisplayName, &value.CoordinatorNodeID, &value.Status, &created, &updated)
	if err != nil {
		return value, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func (s *sqliteIdentityStore) PutEntity(value packagekernel.Entity) (packagekernel.Entity, error) {
	_, err := s.db.Exec(`INSERT INTO entities(id,display_name,coordinator_node_id,status,created_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET display_name=excluded.display_name,coordinator_node_id=excluded.coordinator_node_id,status=excluded.status,updated_at=excluded.updated_at`, value.ID, value.DisplayName, value.CoordinatorNodeID, value.Status, timeText(value.CreatedAt), timeText(value.UpdatedAt))
	if err != nil {
		return packagekernel.Entity{}, err
	}
	return s.GetEntity()
}

func (s *sqliteIdentityStore) ListAccountLinks() ([]packagekernel.AccountLink, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.AccountLink{}
	for rows.Next() {
		value, err := scanAccount(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteIdentityStore) GetAccountLink(id string) (packagekernel.AccountLink, error) {
	return scanAccount(s.db.QueryRow(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links WHERE id=?`, id))
}

func (s *sqliteIdentityStore) FindAccountLink(entityID, provider, providerAccountID string) (packagekernel.AccountLink, error) {
	return scanAccount(s.db.QueryRow(`SELECT id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at FROM account_links WHERE entity_id=? AND provider=? AND provider_account_id=?`, entityID, provider, providerAccountID))
}

func (s *sqliteIdentityStore) PutAccountLink(value packagekernel.AccountLink) (packagekernel.AccountLink, error) {
	_, err := s.db.Exec(`INSERT INTO account_links(id,entity_id,adapter_id,provider,provider_account_id,label,status,metadata,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET label=excluded.label,status=excluded.status,metadata=excluded.metadata,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.AdapterID, value.Provider, value.ProviderAccountID, value.Label, value.Status, jsonText(value.Metadata), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	if err != nil {
		return packagekernel.AccountLink{}, err
	}
	return s.GetAccountLink(value.ID)
}

func (s *sqliteIdentityStore) ListAccountBindings(accountLinkID string) ([]packagekernel.AccountBinding, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,account_link_id,node_id,adapter_id,provider_account_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at FROM account_bindings WHERE account_link_id=? ORDER BY priority DESC,created_at`, accountLinkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.AccountBinding{}
	for rows.Next() {
		value, err := scanBinding(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteIdentityStore) GetAccountBinding(id string) (packagekernel.AccountBinding, error) {
	return scanBinding(s.db.QueryRow(`SELECT id,entity_id,account_link_id,node_id,adapter_id,provider_account_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at FROM account_bindings WHERE id=?`, id))
}

func (s *sqliteIdentityStore) FindActiveAccountBinding(accountLinkID, nodeID, adapterID string) (packagekernel.AccountBinding, error) {
	return scanBinding(s.db.QueryRow(`SELECT id,entity_id,account_link_id,node_id,adapter_id,provider_account_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at FROM account_bindings WHERE account_link_id=? AND node_id=? AND adapter_id=? AND status IN (?,?) ORDER BY priority DESC,created_at LIMIT 1`, accountLinkID, nodeID, adapterID, BindingOnline, BindingDegraded))
}

func (s *sqliteIdentityStore) PutAccountBinding(value packagekernel.AccountBinding) (packagekernel.AccountBinding, error) {
	_, err := s.db.Exec(`INSERT INTO account_bindings(id,entity_id,account_link_id,node_id,adapter_id,provider_account_id,session_ref,capabilities,status,priority,metadata,last_seen,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET node_id=excluded.node_id,adapter_id=excluded.adapter_id,provider_account_id=excluded.provider_account_id,session_ref=excluded.session_ref,capabilities=excluded.capabilities,status=excluded.status,priority=excluded.priority,metadata=excluded.metadata,last_seen=excluded.last_seen,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.AccountLinkID, value.NodeID, value.AdapterID, value.ProviderAccountID, value.SessionRef, jsonText(value.Capabilities), value.Status, value.Priority, jsonText(value.Metadata), timeText(value.LastSeen), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	if err != nil {
		return packagekernel.AccountBinding{}, err
	}
	return s.GetAccountBinding(value.ID)
}
