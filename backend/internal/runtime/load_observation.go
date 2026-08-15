package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"
)

func (c *ControlPlane) PublishLocalLoadObservation(state State) (LoadObservation, bool, error) {
	placement, err := c.GetLoadPlacement(state.LoadID)
	if errors.Is(err, sql.ErrNoRows) {
		return LoadObservation{}, false, nil
	}
	if err != nil {
		return LoadObservation{}, false, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return LoadObservation{}, false, err
	}
	if placement.TargetNodeID != identity.NodeID {
		return LoadObservation{}, false, nil
	}
	observedAt := state.UpdatedAt
	if observedAt.IsZero() {
		observedAt = c.now()
	}
	value := LoadObservation{
		LoadID:            state.LoadID,
		ItemID:            "",
		ServiceID:         state.ServiceID,
		EntityID:          placement.EntityID,
		NodeID:            identity.NodeID,
		PlacementRevision: placement.Revision,
		DesiredStatus:     state.DesiredStatus,
		Status:            state.Status,
		Message:           state.Message,
		Health:            state.Health,
		InstanceCount:     loadInstanceCount(state),
		Process:           state.Process,
		VirtualMachine:    state.VirtualMachine,
		ObservedAt:        observedAt,
	}
	if pocketID, item, ok := c.store.loadPocketContext(state.LoadID); ok {
		value.PocketID = pocketID
		value.ItemID = item.ID
		value.Kind = item.Kind
	}
	if existing, getErr := c.GetLoadObservation(value.LoadID, value.NodeID); getErr == nil {
		if loadObservationEqual(existing, value) {
			return existing, false, nil
		}
	} else if !errors.Is(getErr, sql.ErrNoRows) {
		return LoadObservation{}, false, getErr
	}
	if err := c.applyLoadObservation(value); err != nil {
		return LoadObservation{}, false, err
	}
	c.recordReplicationValue(
		"LOAD_OBSERVATION_UPDATED",
		loadObservationResourceID(value.LoadID, value.NodeID),
		value.EntityID,
		value,
	)
	return value, true, nil
}

func loadObservationEqual(left, right LoadObservation) bool {
	return left.LoadID == right.LoadID &&
		left.PocketID == right.PocketID &&
		left.ServiceID == right.ServiceID &&
		left.ItemID == right.ItemID &&
		left.Kind == right.Kind &&
		left.EntityID == right.EntityID &&
		left.NodeID == right.NodeID &&
		left.PlacementRevision == right.PlacementRevision &&
		left.DesiredStatus == right.DesiredStatus &&
		left.Status == right.Status &&
		left.Message == right.Message &&
		left.InstanceCount == right.InstanceCount &&
		reflect.DeepEqual(left.Process, right.Process) &&
		reflect.DeepEqual(left.VirtualMachine, right.VirtualMachine) &&
		reflect.DeepEqual(left.Health, right.Health)
}

func loadObservationResourceID(loadID, nodeID string) string {
	return loadID + "@" + nodeID
}

func (c *ControlPlane) applyLoadObservation(value LoadObservation) error {
	node, ok := c.store.GetNode(value.NodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if value.EntityID == "" || node.EntityID != value.EntityID || !nodeHasRole(node, NodeRoleHost) {
		return errors.New("load observation must belong to a host node in the entity")
	}
	health, err := json.Marshal(value.Health)
	if err != nil {
		return err
	}
	process, err := json.Marshal(value.Process)
	if err != nil {
		return err
	}
	virtualMachine, err := json.Marshal(value.VirtualMachine)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(
		`INSERT INTO load_observations(load_id,node_id,item_id,kind,service_id,entity_id,placement_revision,desired_status,status,message,health,instance_count,process,virtual_machine,observed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(load_id,node_id) DO UPDATE SET item_id=excluded.item_id,kind=excluded.kind,service_id=excluded.service_id,entity_id=excluded.entity_id,placement_revision=excluded.placement_revision,desired_status=excluded.desired_status,status=excluded.status,message=excluded.message,health=excluded.health,instance_count=excluded.instance_count,process=excluded.process,virtual_machine=excluded.virtual_machine,observed_at=excluded.observed_at`,
		value.LoadID, value.NodeID, value.ItemID, value.Kind, value.ServiceID, value.EntityID,
		value.PlacementRevision, value.DesiredStatus, value.Status, value.Message,
		string(health), value.InstanceCount, string(process), string(virtualMachine), timeText(value.ObservedAt),
	)
	return err
}

func (c *ControlPlane) GetLoadObservation(loadID, nodeID string) (LoadObservation, error) {
	var value LoadObservation
	var health, process, virtualMachine, observed string
	err := c.db.QueryRow(
		`SELECT load_id,item_id,kind,service_id,entity_id,node_id,placement_revision,desired_status,status,message,health,instance_count,process,virtual_machine,observed_at FROM load_observations WHERE load_id=? AND node_id=?`,
		loadID, nodeID,
	).Scan(
		&value.LoadID, &value.ItemID, &value.Kind, &value.ServiceID, &value.EntityID, &value.NodeID,
		&value.PlacementRevision, &value.DesiredStatus, &value.Status,
		&value.Message, &health, &value.InstanceCount, &process, &virtualMachine, &observed,
	)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal([]byte(health), &value.Health); err != nil {
		return LoadObservation{}, err
	}
	if process != "" && process != "null" {
		if err := json.Unmarshal([]byte(process), &value.Process); err != nil {
			return LoadObservation{}, err
		}
	}
	if virtualMachine != "" && virtualMachine != "null" {
		if err := json.Unmarshal([]byte(virtualMachine), &value.VirtualMachine); err != nil {
			return LoadObservation{}, err
		}
	}
	value.ObservedAt = parseTime(observed)
	return value, nil
}

func (c *ControlPlane) ListLoadObservations(loadID string) ([]LoadObservation, error) {
	rows, err := c.db.Query(
		`SELECT node_id FROM load_observations WHERE load_id=? ORDER BY node_id`,
		loadID,
	)
	if err != nil {
		return nil, err
	}
	nodeIDs := []string{}
	for rows.Next() {
		var nodeID string
		if err := rows.Scan(&nodeID); err != nil {
			rows.Close()
			return nil, err
		}
		nodeIDs = append(nodeIDs, nodeID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	values := []LoadObservation{}
	for _, nodeID := range nodeIDs {
		value, err := c.GetLoadObservation(loadID, nodeID)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func latestLoadObservation(values []LoadObservation) (LoadObservation, bool) {
	if len(values) == 0 {
		return LoadObservation{}, false
	}
	latest := values[0]
	for _, value := range values[1:] {
		if value.ObservedAt.After(latest.ObservedAt) {
			latest = value
		}
	}
	return latest, true
}

func loadObservationFresh(value LoadObservation, now time.Time, maximumAge time.Duration) bool {
	return !value.ObservedAt.IsZero() && now.Sub(value.ObservedAt) <= maximumAge
}
