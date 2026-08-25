package runtime

import (
	"database/sql"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteNodeEndpointStore struct {
	db *sql.DB
}

var _ packagekernel.NodeEndpointStore = (*sqliteNodeEndpointStore)(nil)

func (c *ControlPlane) nodeEndpointRepository() packagekernel.NodeEndpointStore {
	if c.nodeEndpointStore != nil {
		return c.nodeEndpointStore
	}
	return &sqliteNodeEndpointStore{db: c.db}
}

func (s *sqliteNodeEndpointStore) ListNodeEndpoints(nodeID string) ([]packagekernel.NodeEndpoint, error) {
	rows, err := s.db.Query(`SELECT id,node_id,capability,url,enabled,last_status_code,last_error,last_attempt_at,created_at,updated_at FROM node_endpoints WHERE node_id=? ORDER BY capability`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.NodeEndpoint{}
	for rows.Next() {
		value, err := scanNodeEndpoint(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteNodeEndpointStore) GetNodeEndpoint(id string) (packagekernel.NodeEndpoint, error) {
	return scanNodeEndpoint(s.db.QueryRow(`SELECT id,node_id,capability,url,enabled,last_status_code,last_error,last_attempt_at,created_at,updated_at FROM node_endpoints WHERE id=?`, id))
}

func (s *sqliteNodeEndpointStore) PutNodeEndpoint(value packagekernel.NodeEndpoint) error {
	_, err := s.db.Exec(`INSERT INTO node_endpoints(id,node_id,capability,url,enabled,last_status_code,last_error,last_attempt_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET node_id=excluded.node_id,capability=excluded.capability,url=excluded.url,enabled=excluded.enabled,last_status_code=excluded.last_status_code,last_error=excluded.last_error,last_attempt_at=excluded.last_attempt_at,updated_at=excluded.updated_at`, value.ID, value.NodeID, value.Capability, value.URL, boolInt(value.Enabled), value.LastStatusCode, value.LastError, nullableTimeText(value.LastAttemptAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	return err
}

func (s *sqliteNodeEndpointStore) UpdateNodeEndpointStatus(id string, statusCode int, lastError string, attemptedAt, updatedAt time.Time) error {
	_, err := s.db.Exec(`UPDATE node_endpoints SET last_status_code=?,last_error=?,last_attempt_at=?,updated_at=? WHERE id=?`, statusCode, lastError, timeText(attemptedAt), timeText(updatedAt), id)
	return err
}

func scanNodeEndpoint(row rowScanner) (packagekernel.NodeEndpoint, error) {
	var value packagekernel.NodeEndpoint
	var enabled int
	var attempted sql.NullString
	var created, updated string
	err := row.Scan(&value.ID, &value.NodeID, &value.Capability, &value.URL, &enabled, &value.LastStatusCode, &value.LastError, &attempted, &created, &updated)
	value.Enabled = enabled != 0
	value.LastAttemptAt = parseNullableTime(attempted)
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, err
}
