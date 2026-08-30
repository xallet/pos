package runtime

import (
	"database/sql"
	"encoding/json"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteComputerInventoryStore adapts the legacy normalized inventory table
// to the kernel's opaque ComputerInventoryStore contract. The runtime owns
// the graph-shaped columns because it owns the versioned observation payload;
// callers above this adapter do not issue SQL or depend on those columns.
type sqliteComputerInventoryStore struct {
	db *sql.DB
}

var _ packagekernel.ComputerInventoryStore = (*sqliteComputerInventoryStore)(nil)

func (c *ControlPlane) computerInventoryRepository() packagekernel.ComputerInventoryStore {
	if c.computerInventoryStore != nil {
		return c.computerInventoryStore
	}
	return &sqliteComputerInventoryStore{db: c.db}
}

func (s *sqliteComputerInventoryStore) GetComputerInventory(nodeID string) (packagekernel.ComputerInventoryRecord, error) {
	row := s.db.QueryRow(`SELECT node_id,entity_id,environment,engines,packages,workers,containers,packets,relations,installations,display,observed_at FROM host_runtime_inventories WHERE node_id=?`, nodeID)
	return scanComputerInventory(row)
}

func (s *sqliteComputerInventoryStore) ListComputerInventories() ([]packagekernel.ComputerInventoryRecord, error) {
	rows, err := s.db.Query(`SELECT node_id,entity_id,environment,engines,packages,workers,containers,packets,relations,installations,display,observed_at FROM host_runtime_inventories ORDER BY node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.ComputerInventoryRecord{}
	for rows.Next() {
		value, err := scanComputerInventory(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteComputerInventoryStore) PutComputerInventory(record packagekernel.ComputerInventoryRecord) error {
	var value HostRuntimeInventory
	if err := json.Unmarshal(record.Payload, &value); err != nil {
		return err
	}
	if value.NodeID == "" {
		value.NodeID = record.NodeID
	}
	if value.EntityID == "" {
		value.EntityID = record.EntityID
	}
	if value.ObservedAt.IsZero() {
		value.ObservedAt = record.ObservedAt
	}
	return writeComputerInventory(s.db, value)
}

type computerInventoryScanner interface {
	Scan(dest ...any) error
}

func scanComputerInventory(scanner computerInventoryScanner) (packagekernel.ComputerInventoryRecord, error) {
	var value HostRuntimeInventory
	var environment, engines, packages, workers, containers, packets, relations, installations, displayPayload, observed string
	if err := scanner.Scan(&value.NodeID, &value.EntityID, &environment, &engines, &packages, &workers, &containers, &packets, &relations, &installations, &displayPayload, &observed); err != nil {
		return packagekernel.ComputerInventoryRecord{}, err
	}
	if environment != "" {
		if err := json.Unmarshal([]byte(environment), &value.Computer); err != nil {
			return packagekernel.ComputerInventoryRecord{}, err
		}
	}
	if err := json.Unmarshal([]byte(engines), &value.Engines); err != nil {
		return packagekernel.ComputerInventoryRecord{}, err
	}
	_ = json.Unmarshal([]byte(packages), &value.Packages)
	_ = json.Unmarshal([]byte(workers), &value.Workers)
	_ = json.Unmarshal([]byte(containers), &value.Containers)
	_ = json.Unmarshal([]byte(packets), &value.Packets)
	_ = json.Unmarshal([]byte(relations), &value.Relations)
	_ = json.Unmarshal([]byte(installations), &value.Installations)
	if displayPayload != "" {
		if err := json.Unmarshal([]byte(displayPayload), &value.DisplayProbe); err != nil {
			return packagekernel.ComputerInventoryRecord{}, err
		}
	}
	if value.Schema == "" {
		value.Schema = "xallet.runtime.inventory.v1"
	}
	value.ObservedAt = parseTime(observed)
	payload, err := json.Marshal(value)
	if err != nil {
		return packagekernel.ComputerInventoryRecord{}, err
	}
	return packagekernel.ComputerInventoryRecord{
		NodeID: value.NodeID, EntityID: value.EntityID, Payload: payload, ObservedAt: value.ObservedAt,
	}, nil
}

func writeComputerInventory(db *sql.DB, value HostRuntimeInventory) error {
	enginesPayload, err := json.Marshal(value.Engines)
	if err != nil {
		return err
	}
	displayPayload, err := json.Marshal(value.DisplayProbe)
	if err != nil {
		return err
	}
	packagesPayload, err := json.Marshal(value.Packages)
	if err != nil {
		return err
	}
	workersPayload, err := json.Marshal(value.Workers)
	if err != nil {
		return err
	}
	containersPayload, err := json.Marshal(value.Containers)
	if err != nil {
		return err
	}
	packetsPayload, err := json.Marshal(value.Packets)
	if err != nil {
		return err
	}
	relationsPayload, err := json.Marshal(value.Relations)
	if err != nil {
		return err
	}
	installationsPayload, err := json.Marshal(value.Installations)
	if err != nil {
		return err
	}
	environmentPayload, err := json.Marshal(value.Computer)
	if err != nil {
		return err
	}
	_, err = db.Exec(
		`INSERT INTO host_runtime_inventories(node_id,entity_id,environment,engines,packages,workers,containers,packets,relations,installations,display,observed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(node_id) DO UPDATE SET entity_id=excluded.entity_id,environment=excluded.environment,engines=excluded.engines,packages=excluded.packages,workers=excluded.workers,containers=excluded.containers,packets=excluded.packets,relations=excluded.relations,installations=excluded.installations,display=excluded.display,observed_at=excluded.observed_at`,
		value.NodeID,
		value.EntityID,
		string(environmentPayload),
		string(enginesPayload),
		string(packagesPayload),
		string(workersPayload),
		string(containersPayload),
		string(packetsPayload),
		string(relationsPayload),
		string(installationsPayload),
		string(displayPayload),
		timeText(value.ObservedAt),
	)
	return err
}
