package runtime

import (
	"database/sql"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteExecutionLeaseStore is the runtime persistence adapter for shared
// execution leases. It owns the conditional SQL claim, not action policy.
type sqliteExecutionLeaseStore struct {
	db *sql.DB
}

var _ packagekernel.ExecutionLeaseStore = (*sqliteExecutionLeaseStore)(nil)

func (c *ControlPlane) executionLeaseRepository() packagekernel.ExecutionLeaseStore {
	if c.executionLeaseStore != nil {
		return c.executionLeaseStore
	}
	return &sqliteExecutionLeaseStore{db: c.db}
}

func (s *sqliteExecutionLeaseStore) GetExecutionLease(actionKey string) (packagekernel.ExecutionLease, error) {
	var value packagekernel.ExecutionLease
	var expires, updated string
	err := s.db.QueryRow(`SELECT action_key,account_link_id,holder_node_id,token,expires_at,updated_at FROM execution_leases WHERE action_key=?`, actionKey).Scan(&value.ActionKey, &value.AccountLinkID, &value.HolderNodeID, &value.Token, &expires, &updated)
	if err != nil {
		return value, err
	}
	value.ExpiresAt, value.UpdatedAt = parseTime(expires), parseTime(updated)
	return value, nil
}

func (s *sqliteExecutionLeaseStore) ClaimExecutionLease(value packagekernel.ExecutionLease, now time.Time) (bool, error) {
	result, err := s.db.Exec(`INSERT INTO execution_leases(action_key,account_link_id,holder_node_id,token,expires_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(action_key) DO UPDATE SET account_link_id=excluded.account_link_id,holder_node_id=excluded.holder_node_id,token=excluded.token,expires_at=excluded.expires_at,updated_at=excluded.updated_at WHERE execution_leases.expires_at<=? OR execution_leases.holder_node_id=excluded.holder_node_id`, value.ActionKey, value.AccountLinkID, value.HolderNodeID, value.Token, timeText(value.ExpiresAt), timeText(value.UpdatedAt), timeText(now))
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

func (s *sqliteExecutionLeaseStore) ReleaseExecutionLease(actionKey, holderNodeID string, now time.Time) error {
	_, err := s.db.Exec(`UPDATE execution_leases SET expires_at=?,updated_at=? WHERE action_key=? AND holder_node_id=?`, timeText(now), timeText(now), actionKey, holderNodeID)
	return err
}

func (s *sqliteExecutionLeaseStore) PutExecutionLease(value packagekernel.ExecutionLease) error {
	_, err := s.db.Exec(`INSERT INTO execution_leases(action_key,account_link_id,holder_node_id,token,expires_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(action_key) DO UPDATE SET account_link_id=excluded.account_link_id,holder_node_id=excluded.holder_node_id,token=excluded.token,expires_at=excluded.expires_at,updated_at=excluded.updated_at`, value.ActionKey, value.AccountLinkID, value.HolderNodeID, value.Token, timeText(value.ExpiresAt), timeText(value.UpdatedAt))
	return err
}
