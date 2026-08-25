package runtime

import (
	"database/sql"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteEntityIngressStore struct {
	db *sql.DB
}

var _ packagekernel.EntityIngressStore = (*sqliteEntityIngressStore)(nil)

func (c *ControlPlane) entityIngressRepository() packagekernel.EntityIngressStore {
	if c.entityIngressStore != nil {
		return c.entityIngressStore
	}
	return &sqliteEntityIngressStore{db: c.db}
}

func (s *sqliteEntityIngressStore) GetEntityIngress(id string) (packagekernel.EntityIngressRecord, error) {
	return scanEntityIngressRecord(s.db.QueryRow(entityIngressSelect+` WHERE id=?`, id))
}

func (s *sqliteEntityIngressStore) ListEntityIngresses() ([]packagekernel.EntityIngressRecord, error) {
	rows, err := s.db.Query(entityIngressSelect + ` ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.EntityIngressRecord{}
	for rows.Next() {
		value, err := scanEntityIngressRecord(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteEntityIngressStore) PutEntityIngress(value packagekernel.EntityIngressRecord) error {
	_, err := s.db.Exec(
		`INSERT INTO entity_ingresses(id,entity_id,name,hostname,path_prefix,target_capability,tls_mode,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,hostname=excluded.hostname,path_prefix=excluded.path_prefix,target_capability=excluded.target_capability,tls_mode=excluded.tls_mode,enabled=excluded.enabled,updated_at=excluded.updated_at`,
		value.ID, value.EntityID, value.Name, value.Hostname, value.PathPrefix,
		value.TargetCapability, value.TLS, boolInt(value.Enabled),
		timeText(value.CreatedAt), timeText(value.UpdatedAt),
	)
	return err
}

const entityIngressSelect = `SELECT id,entity_id,name,hostname,path_prefix,target_capability,tls_mode,enabled,created_at,updated_at FROM entity_ingresses`

func scanEntityIngressRecord(row rowScanner) (packagekernel.EntityIngressRecord, error) {
	var value packagekernel.EntityIngressRecord
	var enabled int
	var created, updated string
	err := row.Scan(
		&value.ID, &value.EntityID, &value.Name, &value.Hostname, &value.PathPrefix,
		&value.TargetCapability, &value.TLS, &enabled, &created, &updated,
	)
	if err != nil {
		return value, err
	}
	value.Enabled = enabled != 0
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}
