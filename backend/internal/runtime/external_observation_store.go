package runtime

import (
	"database/sql"
	"encoding/json"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteExternalObservationStore is the runtime persistence adapter for
// opaque external observations. It never interprets their payload.
type sqliteExternalObservationStore struct {
	db *sql.DB
}

var _ packagekernel.ExternalObservationStore = (*sqliteExternalObservationStore)(nil)

func (c *ControlPlane) externalObservationRepository() packagekernel.ExternalObservationStore {
	if c.externalObservationStore != nil {
		return c.externalObservationStore
	}
	return &sqliteExternalObservationStore{db: c.db}
}

func (s *sqliteExternalObservationStore) ListExternalRuntimeObservations() ([]packagekernel.ExternalRuntimeObservation, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,node_id,package_id,payload,observed_at,updated_at FROM external_runtime_observations ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.ExternalRuntimeObservation{}
	for rows.Next() {
		var value packagekernel.ExternalRuntimeObservation
		var payload, observedAt, updatedAt string
		if err := rows.Scan(&value.ID, &value.EntityID, &value.NodeID, &value.SourcePackageID, &payload, &observedAt, &updatedAt); err != nil {
			return nil, err
		}
		value.Payload = json.RawMessage(payload)
		value.ObservedAt, value.UpdatedAt = parseTime(observedAt), parseTime(updatedAt)
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteExternalObservationStore) PutExternalRuntimeObservation(value packagekernel.ExternalRuntimeObservation) error {
	_, err := s.db.Exec(`INSERT INTO external_runtime_observations(id,entity_id,node_id,package_id,payload,observed_at,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload,observed_at=excluded.observed_at,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.NodeID, value.SourcePackageID, string(value.Payload), timeText(value.ObservedAt), timeText(value.UpdatedAt))
	return err
}
