package runtime

import (
	"database/sql"
	"errors"
	"time"
)

const (
	workloadLeaseDuration       = 30 * time.Second
	workloadObservationFailover = 45 * time.Second
)

func (c *ControlPlane) AcquireWorkloadLease(workloadID string) (WorkloadLease, bool, error) {
	placement, err := c.GetWorkloadPlacement(workloadID)
	if err != nil {
		return WorkloadLease{}, false, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return WorkloadLease{}, false, err
	}
	if placement.TargetNodeID != identity.NodeID {
		return WorkloadLease{}, false, errors.New("only the placed target node can acquire the workload lease")
	}
	now := c.now()
	value := WorkloadLease{
		WorkloadID:   workloadID,
		LoadID:       workloadID,
		PocketID:     workloadID,
		EntityID:     placement.EntityID,
		HolderNodeID: identity.NodeID,
		Token:        routingID("wlease"),
		ExpiresAt:    now.Add(workloadLeaseDuration),
		UpdatedAt:    now,
	}
	actionKey := workloadLeaseActionKey(workloadID)
	result, err := c.db.Exec(
		`INSERT INTO execution_leases(action_key,account_link_id,holder_node_id,token,expires_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(action_key) DO UPDATE SET holder_node_id=excluded.holder_node_id,token=excluded.token,expires_at=excluded.expires_at,updated_at=excluded.updated_at WHERE execution_leases.expires_at<=? OR execution_leases.holder_node_id=excluded.holder_node_id`,
		actionKey, "", value.HolderNodeID, value.Token,
		timeText(value.ExpiresAt), timeText(value.UpdatedAt), timeText(now),
	)
	if err != nil {
		return WorkloadLease{}, false, err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		current, getErr := c.GetWorkloadLease(workloadID)
		return current, false, getErr
	}
	c.recordReplicationValue("EXECUTION_LEASE_CLAIMED", actionKey, value.EntityID, map[string]any{
		"accountLinkId": "",
		"holderNodeId":  value.HolderNodeID,
		"token":         value.Token,
		"expiresAt":     timeText(value.ExpiresAt),
	})
	return value, true, nil
}

func (c *ControlPlane) GetWorkloadLease(workloadID string) (WorkloadLease, error) {
	var value WorkloadLease
	var expires, updated string
	value.WorkloadID = workloadID
	value.LoadID = workloadID
	value.PocketID = workloadID
	err := c.db.QueryRow(
		`SELECT holder_node_id,token,expires_at,updated_at FROM execution_leases WHERE action_key=?`,
		workloadLeaseActionKey(workloadID),
	).Scan(&value.HolderNodeID, &value.Token, &expires, &updated)
	if err != nil {
		return value, err
	}
	value.ExpiresAt, value.UpdatedAt = parseTime(expires), parseTime(updated)
	if placement, getErr := c.GetWorkloadPlacement(workloadID); getErr == nil {
		value.EntityID = placement.EntityID
	}
	return value, nil
}

func (c *ControlPlane) ReleaseWorkloadLease(workloadID string) error {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	now := c.now()
	_, err = c.db.Exec(
		`UPDATE execution_leases SET expires_at=?,updated_at=? WHERE action_key=? AND holder_node_id=?`,
		timeText(now), timeText(now), workloadLeaseActionKey(workloadID), identity.NodeID,
	)
	return err
}

func (c *ControlPlane) ValidateWorkloadFailover(placement WorkloadPlacement) error {
	now := c.now()
	if lease, err := c.GetWorkloadLease(placement.WorkloadID); err == nil {
		if lease.HolderNodeID == placement.TargetNodeID && lease.ExpiresAt.After(now) {
			return errors.New("workload lease is still active on the current host")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if observation, err := c.GetWorkloadObservation(placement.WorkloadID, placement.TargetNodeID); err == nil {
		if workloadObservationFresh(observation, now, workloadObservationFailover) {
			return errors.New("current workload observation is still fresh")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if inventory, err := c.GetHostRuntimeInventory(placement.TargetNodeID); err == nil {
		if now.Sub(inventory.ObservedAt) <= runtimeInventoryFreshness {
			return errors.New("current host runtime inventory is still fresh")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return nil
}

func workloadLeaseActionKey(workloadID string) string {
	return "workload:" + workloadID
}
