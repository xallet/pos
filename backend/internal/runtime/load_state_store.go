package runtime

import (
	"database/sql"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteLoadStateStore is the runtime adapter for the kernel-owned final Load
// state contract. It contains SQL mechanics only; reconciliation policy and
// Package lifecycle decisions remain in runtime.
type sqliteLoadStateStore struct {
	db *sql.DB
}

var _ packagekernel.LoadStateStore = (*sqliteLoadStateStore)(nil)

func (c *ControlPlane) loadStateRepository() packagekernel.LoadStateStore {
	if c.loadStateStore != nil {
		return c.loadStateStore
	}
	return &sqliteLoadStateStore{db: c.db}
}

func (s *sqliteLoadStateStore) GetLoadState(loadID string) (packagekernel.LoadStateRecord, error) {
	return scanLoadState(s.db.QueryRow(`SELECT load_id,service_id,builder_package_id,desired_status,status,health_status,updated_at FROM load_states WHERE load_id=?`, loadID))
}

func (s *sqliteLoadStateStore) ListLoadStates() ([]packagekernel.LoadStateRecord, error) {
	rows, err := s.db.Query(`SELECT load_id,service_id,builder_package_id,desired_status,status,health_status,updated_at FROM load_states ORDER BY load_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.LoadStateRecord{}
	for rows.Next() {
		value, err := scanLoadState(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteLoadStateStore) PutLoadState(value packagekernel.LoadStateRecord) error {
	_, err := s.db.Exec(
		`INSERT INTO load_states(load_id,service_id,builder_package_id,desired_status,status,health_status,updated_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(load_id) DO UPDATE SET service_id=excluded.service_id,builder_package_id=excluded.builder_package_id,desired_status=excluded.desired_status,status=excluded.status,health_status=excluded.health_status,updated_at=excluded.updated_at`,
		value.LoadID, value.ServiceID, value.BuilderPackageID, value.DesiredStatus, value.Status, value.HealthStatus, timeText(value.UpdatedAt),
	)
	return err
}

func (s *sqliteLoadStateStore) DeleteLoadState(loadID string) error {
	_, err := s.db.Exec(`DELETE FROM load_states WHERE load_id=?`, loadID)
	return err
}

func scanLoadState(row interface{ Scan(...any) error }) (packagekernel.LoadStateRecord, error) {
	var value packagekernel.LoadStateRecord
	var updated string
	if err := row.Scan(&value.LoadID, &value.ServiceID, &value.BuilderPackageID, &value.DesiredStatus, &value.Status, &value.HealthStatus, &updated); err != nil {
		return value, err
	}
	value.UpdatedAt = parseTime(updated)
	return value, nil
}
