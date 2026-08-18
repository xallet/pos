package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"
)

// loadObservationHeartbeat refreshes unchanged Load state often enough for
// placement/failover consumers to distinguish a live executor from an old
// replicated observation, without producing an event on every reconcile pass.
const loadObservationHeartbeat = 15 * time.Second

func (c *ControlPlane) PublishLocalLoadObservation(state State) (LoadObservation, bool, error) {
	placement, err := c.GetLoadPlacement(state.LoadID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return LoadObservation{}, false, err
	}
	hasPlacement := err == nil
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return LoadObservation{}, false, err
	}
	if hasPlacement && placement.TargetNodeID != identity.NodeID {
		return LoadObservation{}, false, nil
	}
	entityID := placement.EntityID
	placementRevision := placement.Revision
	if !hasPlacement {
		// A local Pocket Item can be useful before it participates in
		// distributed placement—for example a Browser Use proxy bound to this
		// Computer. Keep that execution observable as an explicit unplanned
		// local Load rather than omitting it from the Computer monitor.
		entity, entityErr := c.GetEntity()
		if entityErr != nil {
			return LoadObservation{}, false, entityErr
		}
		entityID = entity.ID
		placementRevision = 0
	}
	// State.UpdatedAt records when the desired/observed state changed. It is
	// not a liveness timestamp: a steady healthy Load must still periodically
	// prove that its executor is reporting. Use the control-plane clock for
	// this observation heartbeat instead.
	observedAt := c.now()
	value := LoadObservation{
		LoadID:            state.LoadID,
		ItemID:            "",
		ServiceID:         state.ServiceID,
		EntityID:          entityID,
		NodeID:            identity.NodeID,
		PlacementRevision: placementRevision,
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
	var previous *LoadObservation
	if existing, getErr := c.GetLoadObservation(value.LoadID, value.NodeID); getErr == nil {
		previous = &existing
		if loadObservationEqual(existing, value) && loadObservationFresh(existing, observedAt, loadObservationHeartbeat) {
			return existing, false, nil
		}
	} else if !errors.Is(getErr, sql.ErrNoRows) {
		return LoadObservation{}, false, getErr
	}
	if err := c.applyLoadObservation(value); err != nil {
		return LoadObservation{}, false, err
	}
	// A Load's detailed diagnostics belong to its host Computer. Peers need
	// operator-relevant lifecycle and health state, but must never receive
	// workload messages, process command lines, or VM implementation details.
	// Keep the local observation intact for the host's explicit drill-down API
	// and project a separate, privacy-safe value for replication.
	replicated := replicatedLoadObservation(value)
	c.recordReplicationValue(
		"LOAD_OBSERVATION_UPDATED",
		loadObservationResourceID(value.LoadID, value.NodeID),
		value.EntityID,
		replicated,
	)
	if loadObservationLifecycleChanged(previous, value) {
		details := map[string]any{
			"status":            value.Status,
			"desiredStatus":     value.DesiredStatus,
			"health":            value.Health.Status,
			"instanceCount":     value.InstanceCount,
			"placementRevision": value.PlacementRevision,
		}
		if previous != nil {
			details["previousStatus"] = previous.Status
			details["previousDesiredStatus"] = previous.DesiredStatus
			details["previousHealth"] = previous.Health.Status
			details["previousInstanceCount"] = previous.InstanceCount
			details["previousPlacementRevision"] = previous.PlacementRevision
		}
		c.audit(value.EntityID, "LOAD_OBSERVATION_CHANGED", value.LoadID, details)
	}
	return value, true, nil
}

// loadObservationLifecycleChanged identifies an operator-meaningful change.
// The observation message is intentionally excluded because it can contain
// host or workload-private diagnostics. A steady executor heartbeat is also
// excluded so the audit trail records lifecycle, not polling cadence.
func loadObservationLifecycleChanged(previous *LoadObservation, current LoadObservation) bool {
	if previous == nil {
		return true
	}
	return previous.PlacementRevision != current.PlacementRevision ||
		previous.DesiredStatus != current.DesiredStatus ||
		previous.Status != current.Status ||
		previous.Health.Status != current.Health.Status ||
		previous.InstanceCount != current.InstanceCount
}

func computerLoadPlacementState(loadID, nodeID string, revision int, placements map[string]LoadPlacement) ComputerLoadPlacementState {
	if placement, found := placements[loadID]; found {
		if placement.TargetNodeID == nodeID && placement.Revision == revision {
			return ComputerLoadPlacementCurrent
		}
		return ComputerLoadPlacementHistorical
	}
	if revision == 0 {
		return ComputerLoadPlacementUnplanned
	}
	return ComputerLoadPlacementHistorical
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
		reflect.DeepEqual(left.Health, right.Health) &&
		reflect.DeepEqual(left.Process, right.Process) &&
		reflect.DeepEqual(left.VirtualMachine, right.VirtualMachine)
}

func loadObservationResourceID(loadID, nodeID string) string {
	return loadID + "@" + nodeID
}

// replicatedLoadObservation retains the portable operator view of a Load.
// The omitted fields can contain machine paths, commands, credentials passed
// on a command line, and other local workload diagnostics.
func replicatedLoadObservation(value LoadObservation) LoadObservation {
	value.Message = ""
	value.Health.Message = ""
	value.Process = nil
	value.VirtualMachine = nil
	return value
}

// validateReplicatedLoadObservation makes the privacy boundary enforced rather
// than conventional: a malformed or older peer must not be able to store
// host-private diagnostics through the replication channel.
func validateReplicatedLoadObservation(value LoadObservation) error {
	if value.Message != "" || value.Health.Message != "" || value.Process != nil || value.VirtualMachine != nil {
		return errors.New("replicated load observation must not include host-private detail")
	}
	return nil
}

func (c *ControlPlane) applyReplicatedLoadObservation(value LoadObservation) error {
	if err := validateReplicatedLoadObservation(value); err != nil {
		return err
	}
	return c.applyLoadObservation(value)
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
		`INSERT INTO load_observations(load_id,node_id,pocket_id,item_id,kind,service_id,entity_id,placement_revision,desired_status,status,message,health,instance_count,process,virtual_machine,observed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(load_id,node_id) DO UPDATE SET pocket_id=excluded.pocket_id,item_id=excluded.item_id,kind=excluded.kind,service_id=excluded.service_id,entity_id=excluded.entity_id,placement_revision=excluded.placement_revision,desired_status=excluded.desired_status,status=excluded.status,message=excluded.message,health=excluded.health,instance_count=excluded.instance_count,process=excluded.process,virtual_machine=excluded.virtual_machine,observed_at=excluded.observed_at`,
		value.LoadID, value.NodeID, value.PocketID, value.ItemID, value.Kind, value.ServiceID, value.EntityID,
		value.PlacementRevision, value.DesiredStatus, value.Status, value.Message,
		string(health), value.InstanceCount, string(process), string(virtualMachine), timeText(value.ObservedAt),
	)
	return err
}

func (c *ControlPlane) GetLoadObservation(loadID, nodeID string) (LoadObservation, error) {
	var value LoadObservation
	var health, process, virtualMachine, observed string
	err := c.db.QueryRow(
		`SELECT load_id,pocket_id,item_id,kind,service_id,entity_id,node_id,placement_revision,desired_status,status,message,health,instance_count,process,virtual_machine,observed_at FROM load_observations WHERE load_id=? AND node_id=?`,
		loadID, nodeID,
	).Scan(
		&value.LoadID, &value.PocketID, &value.ItemID, &value.Kind, &value.ServiceID, &value.EntityID, &value.NodeID,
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

// ListComputerLoadViews returns a privacy-safe operational drill-down for one
// host Computer in the active entity. Detailed Load observations remain on
// their Load-specific API because messages, process state, and VM state can
// contain workload-private values.
func (c *ControlPlane) ListComputerLoadViews(nodeID string) ([]ComputerLoadView, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return nil, err
	}
	placements, err := c.ListLoadPlacements()
	if err != nil {
		return nil, err
	}
	placementsByLoadID := make(map[string]LoadPlacement, len(placements))
	for _, placement := range placements {
		if placement.EntityID == entity.ID {
			placementsByLoadID[placement.LoadID] = placement
		}
	}
	rows, err := c.db.Query(
		`SELECT load_id,pocket_id,item_id,kind,service_id,placement_revision,desired_status,status,health,instance_count,observed_at FROM load_observations WHERE node_id=? AND entity_id=? ORDER BY observed_at DESC,load_id`,
		nodeID, entity.ID,
	)
	if err != nil {
		return nil, err
	}
	// Materialize the query before assessing failover. AssessLoadFailover
	// performs further database reads; doing that while this SQLite iterator is
	// open can leave the connection waiting on its own active result set.
	values := []ComputerLoadView{}
	now := c.now()
	for rows.Next() {
		var value ComputerLoadView
		var healthPayload, observed string
		var revision int
		if err := rows.Scan(
			&value.LoadID, &value.PocketID, &value.ItemID, &value.Kind, &value.ServiceID,
			&revision, &value.DesiredStatus, &value.Status, &healthPayload, &value.InstanceCount, &observed,
		); err != nil {
			return nil, err
		}
		var health HealthState
		if err := json.Unmarshal([]byte(healthPayload), &health); err != nil {
			return nil, err
		}
		value.Health = health.Status
		value.ObservedAt = parseTime(observed)
		value.Fresh = loadObservationFresh(LoadObservation{ObservedAt: value.ObservedAt}, now, loadObservationFailover)
		value.PlacementState = computerLoadPlacementState(value.LoadID, nodeID, revision, placementsByLoadID)
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for index := range values {
		if values[index].PlacementState != ComputerLoadPlacementCurrent {
			continue
		}
		values[index].CurrentPlacement = true
		if assessment, assessmentErr := c.AssessLoadFailover(values[index].LoadID); assessmentErr == nil {
			values[index].Failover = &assessment
		}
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
	return observedAtFresh(value.ObservedAt, now, maximumAge)
}
