package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"time"
)

func (c *ControlPlane) PublishLocalWorkloadObservation(state State) (WorkloadObservation, bool, error) {
	placement, err := c.GetWorkloadPlacement(state.WorkloadID)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkloadObservation{}, false, nil
	}
	if err != nil {
		return WorkloadObservation{}, false, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return WorkloadObservation{}, false, err
	}
	if placement.TargetNodeID != identity.NodeID {
		return WorkloadObservation{}, false, nil
	}
	observedAt := state.UpdatedAt
	if observedAt.IsZero() {
		observedAt = c.now()
	}
	value := WorkloadObservation{
		WorkloadID:        state.WorkloadID,
		ServiceID:         state.ServiceID,
		EntityID:          placement.EntityID,
		NodeID:            identity.NodeID,
		PlacementRevision: placement.Revision,
		DesiredStatus:     state.DesiredStatus,
		Status:            state.Status,
		Message:           state.Message,
		Health:            state.Health,
		ObservedAt:        observedAt,
	}
	if existing, getErr := c.GetWorkloadObservation(value.WorkloadID, value.NodeID); getErr == nil {
		if workloadObservationEqual(existing, value) {
			return existing, false, nil
		}
	} else if !errors.Is(getErr, sql.ErrNoRows) {
		return WorkloadObservation{}, false, getErr
	}
	if err := c.applyWorkloadObservation(value); err != nil {
		return WorkloadObservation{}, false, err
	}
	c.recordReplicationValue(
		"WORKLOAD_OBSERVATION_UPDATED",
		workloadObservationResourceID(value.WorkloadID, value.NodeID),
		value.EntityID,
		value,
	)
	return value, true, nil
}

func workloadObservationEqual(left, right WorkloadObservation) bool {
	return left.WorkloadID == right.WorkloadID &&
		left.ServiceID == right.ServiceID &&
		left.EntityID == right.EntityID &&
		left.NodeID == right.NodeID &&
		left.PlacementRevision == right.PlacementRevision &&
		left.DesiredStatus == right.DesiredStatus &&
		left.Status == right.Status &&
		left.Message == right.Message &&
		reflect.DeepEqual(left.Health, right.Health)
}

func workloadObservationResourceID(workloadID, nodeID string) string {
	return workloadID + "@" + nodeID
}

func (c *ControlPlane) applyWorkloadObservation(value WorkloadObservation) error {
	node, ok := c.store.GetNode(value.NodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if value.EntityID == "" || node.EntityID != value.EntityID || !nodeHasRole(node, NodeRoleHost) {
		return errors.New("workload observation must belong to a host node in the entity")
	}
	health, err := json.Marshal(value.Health)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(
		`INSERT INTO workload_observations(workload_id,node_id,service_id,entity_id,placement_revision,desired_status,status,message,health,observed_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(workload_id,node_id) DO UPDATE SET service_id=excluded.service_id,entity_id=excluded.entity_id,placement_revision=excluded.placement_revision,desired_status=excluded.desired_status,status=excluded.status,message=excluded.message,health=excluded.health,observed_at=excluded.observed_at`,
		value.WorkloadID, value.NodeID, value.ServiceID, value.EntityID,
		value.PlacementRevision, value.DesiredStatus, value.Status, value.Message,
		string(health), timeText(value.ObservedAt),
	)
	return err
}

func (c *ControlPlane) GetWorkloadObservation(workloadID, nodeID string) (WorkloadObservation, error) {
	var value WorkloadObservation
	var health, observed string
	err := c.db.QueryRow(
		`SELECT workload_id,service_id,entity_id,node_id,placement_revision,desired_status,status,message,health,observed_at FROM workload_observations WHERE workload_id=? AND node_id=?`,
		workloadID, nodeID,
	).Scan(
		&value.WorkloadID, &value.ServiceID, &value.EntityID, &value.NodeID,
		&value.PlacementRevision, &value.DesiredStatus, &value.Status,
		&value.Message, &health, &observed,
	)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal([]byte(health), &value.Health); err != nil {
		return WorkloadObservation{}, err
	}
	value.ObservedAt = parseTime(observed)
	return value, nil
}

func (c *ControlPlane) ListWorkloadObservations(workloadID string) ([]WorkloadObservation, error) {
	rows, err := c.db.Query(
		`SELECT node_id FROM workload_observations WHERE workload_id=? ORDER BY node_id`,
		workloadID,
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
	values := []WorkloadObservation{}
	for _, nodeID := range nodeIDs {
		value, err := c.GetWorkloadObservation(workloadID, nodeID)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, nil
}

func latestWorkloadObservation(values []WorkloadObservation) (WorkloadObservation, bool) {
	if len(values) == 0 {
		return WorkloadObservation{}, false
	}
	latest := values[0]
	for _, value := range values[1:] {
		if value.ObservedAt.After(latest.ObservedAt) {
			latest = value
		}
	}
	return latest, true
}

func workloadObservationFresh(value WorkloadObservation, now time.Time, maximumAge time.Duration) bool {
	return !value.ObservedAt.IsZero() && now.Sub(value.ObservedAt) <= maximumAge
}
