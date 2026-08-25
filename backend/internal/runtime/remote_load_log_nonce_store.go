package runtime

import (
	"database/sql"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteRemoteLoadLogNonceStore struct {
	db *sql.DB
}

var _ packagekernel.RemoteLoadLogNonceStore = (*sqliteRemoteLoadLogNonceStore)(nil)

func (c *ControlPlane) remoteLoadLogNonceRepository() packagekernel.RemoteLoadLogNonceStore {
	if c.remoteLoadLogNonceStore != nil {
		return c.remoteLoadLogNonceStore
	}
	return &sqliteRemoteLoadLogNonceStore{db: c.db}
}

func (s *sqliteRemoteLoadLogNonceStore) PruneRemoteLoadLogNonces(olderThan time.Time) error {
	_, err := s.db.Exec(`DELETE FROM remote_load_log_nonces WHERE created_at<?`, timeText(olderThan))
	return err
}

func (s *sqliteRemoteLoadLogNonceStore) RecordRemoteLoadLogNonce(value packagekernel.RemoteLoadLogNonce) (bool, error) {
	result, err := s.db.Exec(
		`INSERT OR IGNORE INTO remote_load_log_nonces(nonce,source_node_id,load_id,created_at) VALUES(?,?,?,?)`,
		value.Nonce, value.SourceNodeID, value.LoadID, timeText(value.CreatedAt),
	)
	if err != nil {
		return false, err
	}
	inserted, err := result.RowsAffected()
	return inserted == 1, err
}
