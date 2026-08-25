package runtime

import (
	"database/sql"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteObservationGrantStore is the runtime persistence adapter for Package
// observation grants. Trust and composition policy stay outside this adapter.
type sqliteObservationGrantStore struct {
	db *sql.DB
}

var _ packagekernel.ObservationGrantStore = (*sqliteObservationGrantStore)(nil)

func (c *ControlPlane) observationGrantRepository() packagekernel.ObservationGrantStore {
	if c.observationGrantStore != nil {
		return c.observationGrantStore
	}
	return &sqliteObservationGrantStore{db: c.db}
}

func (s *sqliteObservationGrantStore) GetObservationGrant(id string) (packagekernel.ObservationGrant, error) {
	return scanObservationGrant(s.db.QueryRow(`SELECT id,entity_id,package_id,node_id,allow_details,enabled,created_at,updated_at FROM package_observation_grants WHERE id=?`, id))
}

func (s *sqliteObservationGrantStore) FindObservationGrant(entityID, packageID, nodeID string) (packagekernel.ObservationGrant, error) {
	return scanObservationGrant(s.db.QueryRow(`SELECT id,entity_id,package_id,node_id,allow_details,enabled,created_at,updated_at FROM package_observation_grants WHERE entity_id=? AND package_id=? AND (node_id=? OR node_id='') ORDER BY CASE WHEN node_id=? THEN 0 ELSE 1 END LIMIT 1`, entityID, packageID, nodeID, nodeID))
}

func (s *sqliteObservationGrantStore) ListObservationGrants(entityID string) ([]packagekernel.ObservationGrant, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,package_id,node_id,allow_details,enabled,created_at,updated_at FROM package_observation_grants WHERE entity_id=? ORDER BY created_at`, entityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.ObservationGrant{}
	for rows.Next() {
		value, err := scanObservationGrant(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteObservationGrantStore) PutObservationGrant(value packagekernel.ObservationGrant) error {
	_, err := s.db.Exec(`INSERT INTO package_observation_grants(id,entity_id,package_id,node_id,allow_details,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET package_id=excluded.package_id,node_id=excluded.node_id,allow_details=excluded.allow_details,enabled=excluded.enabled,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.PackageID, value.NodeID, boolInt(value.AllowDetails), boolInt(value.Enabled), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	return err
}

func scanObservationGrant(row interface{ Scan(...any) error }) (packagekernel.ObservationGrant, error) {
	var value packagekernel.ObservationGrant
	var allowDetails, enabled int
	var created, updated string
	err := row.Scan(&value.ID, &value.EntityID, &value.PackageID, &value.NodeID, &allowDetails, &enabled, &created, &updated)
	if err != nil {
		return value, err
	}
	value.AllowDetails, value.Enabled = allowDetails != 0, enabled != 0
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}
