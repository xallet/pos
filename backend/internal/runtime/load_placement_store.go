package runtime

import (
	"database/sql"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteLoadPlacementStore struct {
	db *sql.DB
}

var _ packagekernel.LoadPlacementStore = (*sqliteLoadPlacementStore)(nil)

func (c *ControlPlane) loadPlacementRepository() packagekernel.LoadPlacementStore {
	if c.loadPlacementStore != nil {
		return c.loadPlacementStore
	}
	return &sqliteLoadPlacementStore{db: c.db}
}

func (s *sqliteLoadPlacementStore) GetLoadPlacement(loadID string) (packagekernel.LoadPlacementRecord, error) {
	return scanLoadPlacementRecord(s.db.QueryRow(loadPlacementSelect+` WHERE load_id=?`, loadID))
}

func (s *sqliteLoadPlacementStore) ListLoadPlacements() ([]packagekernel.LoadPlacementRecord, error) {
	rows, err := s.db.Query(loadPlacementSelect + ` ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.LoadPlacementRecord{}
	for rows.Next() {
		value, err := scanLoadPlacementRecord(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteLoadPlacementStore) PutLoadPlacement(value packagekernel.LoadPlacementRecord) error {
	_, err := s.db.Exec(
		`INSERT INTO load_placements(load_id,pocket_id,service_id,entity_id,target_node_id,guest_computer_id,package_id,engine_id,revision,status,reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(load_id) DO UPDATE SET pocket_id=excluded.pocket_id,service_id=excluded.service_id,entity_id=excluded.entity_id,target_node_id=excluded.target_node_id,guest_computer_id=excluded.guest_computer_id,package_id=excluded.package_id,engine_id=excluded.engine_id,revision=excluded.revision,status=excluded.status,reason=excluded.reason,updated_at=excluded.updated_at`,
		value.LoadID, value.PocketID, value.ServiceID, value.EntityID, value.TargetNodeID,
		value.GuestComputerID, value.PackageID, value.EngineID, value.Revision, value.Status,
		value.Reason, timeText(value.CreatedAt), timeText(value.UpdatedAt),
	)
	return err
}

const loadPlacementSelect = `SELECT load_id,pocket_id,service_id,entity_id,target_node_id,guest_computer_id,package_id,engine_id,revision,status,reason,created_at,updated_at FROM load_placements`

func scanLoadPlacementRecord(row rowScanner) (packagekernel.LoadPlacementRecord, error) {
	var value packagekernel.LoadPlacementRecord
	var created, updated string
	err := row.Scan(
		&value.LoadID, &value.PocketID, &value.ServiceID, &value.EntityID, &value.TargetNodeID,
		&value.GuestComputerID, &value.PackageID, &value.EngineID, &value.Revision,
		&value.Status, &value.Reason, &created, &updated,
	)
	if err != nil {
		return value, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}
