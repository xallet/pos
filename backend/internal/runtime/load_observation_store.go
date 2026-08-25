package runtime

import (
	"database/sql"
	"encoding/json"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteLoadObservationStore struct {
	db *sql.DB
}

var _ packagekernel.LoadObservationStore = (*sqliteLoadObservationStore)(nil)

func (c *ControlPlane) loadObservationRepository() packagekernel.LoadObservationStore {
	if c.loadObservationStore != nil {
		return c.loadObservationStore
	}
	return &sqliteLoadObservationStore{db: c.db}
}

func (s *sqliteLoadObservationStore) GetLoadObservation(loadID, nodeID string) (packagekernel.LoadObservationRecord, error) {
	return scanLoadObservationRecord(s.db.QueryRow(loadObservationSelect+` WHERE load_id=? AND node_id=?`, loadID, nodeID))
}

func (s *sqliteLoadObservationStore) ListLoadObservations(loadID string) ([]packagekernel.LoadObservationRecord, error) {
	rows, err := s.db.Query(loadObservationSelect+` WHERE load_id=? ORDER BY node_id`, loadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.LoadObservationRecord{}
	for rows.Next() {
		value, err := scanLoadObservationRecord(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteLoadObservationStore) ListComputerLoadObservations(nodeID, entityID string) ([]packagekernel.LoadObservationSummaryRecord, error) {
	rows, err := s.db.Query(
		`SELECT load_id,pocket_id,item_id,kind,service_id,placement_revision,builder_package_id,desired_status,status,health,instance_count,observed_at FROM load_observations WHERE node_id=? AND entity_id=? ORDER BY observed_at DESC,load_id`,
		nodeID, entityID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.LoadObservationSummaryRecord{}
	for rows.Next() {
		var value packagekernel.LoadObservationSummaryRecord
		var health, observed string
		if err := rows.Scan(
			&value.LoadID, &value.PocketID, &value.ItemID, &value.Kind, &value.ServiceID,
			&value.PlacementRevision, &value.BuilderPackageID, &value.DesiredStatus, &value.Status, &health,
			&value.InstanceCount, &observed,
		); err != nil {
			return nil, err
		}
		value.Health = json.RawMessage(health)
		value.ObservedAt = parseTime(observed)
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteLoadObservationStore) PutLoadObservation(value packagekernel.LoadObservationRecord) error {
	_, err := s.db.Exec(
		`INSERT INTO load_observations(load_id,node_id,pocket_id,item_id,kind,service_id,entity_id,placement_revision,builder_package_id,desired_status,status,message,health,instance_count,process,virtual_machine,observed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(load_id,node_id) DO UPDATE SET pocket_id=excluded.pocket_id,item_id=excluded.item_id,kind=excluded.kind,service_id=excluded.service_id,entity_id=excluded.entity_id,placement_revision=excluded.placement_revision,builder_package_id=excluded.builder_package_id,desired_status=excluded.desired_status,status=excluded.status,message=excluded.message,health=excluded.health,instance_count=excluded.instance_count,process=excluded.process,virtual_machine=excluded.virtual_machine,observed_at=excluded.observed_at`,
		value.LoadID, value.NodeID, value.PocketID, value.ItemID, value.Kind, value.ServiceID, value.EntityID,
		value.PlacementRevision, value.BuilderPackageID, value.DesiredStatus, value.Status, value.Message,
		value.Health, value.InstanceCount, value.Process, value.VirtualMachine, timeText(value.ObservedAt),
	)
	return err
}

const loadObservationSelect = `SELECT load_id,pocket_id,item_id,kind,service_id,entity_id,node_id,placement_revision,builder_package_id,desired_status,status,message,health,instance_count,process,virtual_machine,observed_at FROM load_observations`

func scanLoadObservationRecord(row rowScanner) (packagekernel.LoadObservationRecord, error) {
	var value packagekernel.LoadObservationRecord
	var health, process, virtualMachine, observed string
	err := row.Scan(
		&value.LoadID, &value.PocketID, &value.ItemID, &value.Kind, &value.ServiceID, &value.EntityID, &value.NodeID,
		&value.PlacementRevision, &value.BuilderPackageID, &value.DesiredStatus, &value.Status,
		&value.Message, &health, &value.InstanceCount, &process, &virtualMachine, &observed,
	)
	if err != nil {
		return value, err
	}
	value.Health = json.RawMessage(health)
	value.Process = json.RawMessage(process)
	value.VirtualMachine = json.RawMessage(virtualMachine)
	value.ObservedAt = parseTime(observed)
	return value, nil
}
