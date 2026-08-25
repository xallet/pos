package runtime

import (
	"database/sql"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteLoadReplicaStore struct {
	db *sql.DB
}

var _ packagekernel.LoadReplicaStore = (*sqliteLoadReplicaStore)(nil)

func (c *ControlPlane) loadReplicaRepository() packagekernel.LoadReplicaStore {
	if c.loadReplicaStore != nil {
		return c.loadReplicaStore
	}
	return &sqliteLoadReplicaStore{db: c.db}
}

func (s *sqliteLoadReplicaStore) ListLoadReplicaMembers(parentLoadID string) ([]packagekernel.LoadReplicaMemberRecord, error) {
	rows, err := s.db.Query(
		`SELECT ordinal,load_id,service_id,updated_at FROM load_replica_members WHERE parent_load_id=? ORDER BY ordinal`,
		parentLoadID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.LoadReplicaMemberRecord{}
	for rows.Next() {
		var value packagekernel.LoadReplicaMemberRecord
		var updated string
		if err := rows.Scan(&value.Ordinal, &value.LoadID, &value.ServiceID, &updated); err != nil {
			return nil, err
		}
		value.ParentLoadID = parentLoadID
		value.UpdatedAt = parseTime(updated)
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteLoadReplicaStore) ReplaceLoadReplicaMembers(parentLoadID, serviceID string, members []packagekernel.LoadReplicaMemberRecord, updatedAt time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM load_replica_members WHERE parent_load_id=?`, parentLoadID); err != nil {
		return err
	}
	for _, member := range members {
		if _, err := tx.Exec(
			`INSERT INTO load_replica_members(parent_load_id,ordinal,load_id,service_id,updated_at) VALUES(?,?,?,?,?)`,
			parentLoadID, member.Ordinal, member.LoadID, serviceID, timeText(updatedAt),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}
