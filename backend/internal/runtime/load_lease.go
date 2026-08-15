package runtime

import (
	"database/sql"
	"errors"
	"time"
)

const (
	loadLeaseDuration       = 30 * time.Second
	loadObservationFailover = 45 * time.Second
)

func (c *ControlPlane) AcquireLoadLease(loadID string) (LoadLease, bool, error) {
	placement, err := c.GetLoadPlacement(loadID)
	if err != nil {
		return LoadLease{}, false, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return LoadLease{}, false, err
	}
	if placement.TargetNodeID != identity.NodeID {
		return LoadLease{}, false, errors.New("only the placed target node can acquire the load lease")
	}
	now := c.now()
	value := LoadLease{
		LoadID:       loadID,
		PocketID:     c.store.PocketIDForLoad(loadID),
		EntityID:     placement.EntityID,
		HolderNodeID: identity.NodeID,
		Token:        routingID("wlease"),
		ExpiresAt:    now.Add(loadLeaseDuration),
		UpdatedAt:    now,
	}
	actionKey := loadLeaseActionKey(loadID)
	result, err := c.db.Exec(
		`INSERT INTO execution_leases(action_key,account_link_id,holder_node_id,token,expires_at,updated_at) VALUES(?,?,?,?,?,?) ON CONFLICT(action_key) DO UPDATE SET holder_node_id=excluded.holder_node_id,token=excluded.token,expires_at=excluded.expires_at,updated_at=excluded.updated_at WHERE execution_leases.expires_at<=? OR execution_leases.holder_node_id=excluded.holder_node_id`,
		actionKey, "", value.HolderNodeID, value.Token,
		timeText(value.ExpiresAt), timeText(value.UpdatedAt), timeText(now),
	)
	if err != nil {
		return LoadLease{}, false, err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		current, getErr := c.GetLoadLease(loadID)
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

func (c *ControlPlane) GetLoadLease(loadID string) (LoadLease, error) {
	var value LoadLease
	var expires, updated string
	value.LoadID = loadID
	value.PocketID = c.store.PocketIDForLoad(loadID)
	err := c.db.QueryRow(
		`SELECT holder_node_id,token,expires_at,updated_at FROM execution_leases WHERE action_key=?`,
		loadLeaseActionKey(loadID),
	).Scan(&value.HolderNodeID, &value.Token, &expires, &updated)
	if err != nil {
		return value, err
	}
	value.ExpiresAt, value.UpdatedAt = parseTime(expires), parseTime(updated)
	if placement, getErr := c.GetLoadPlacement(loadID); getErr == nil {
		value.EntityID = placement.EntityID
	}
	return value, nil
}

func (c *ControlPlane) ReleaseLoadLease(loadID string) error {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	now := c.now()
	_, err = c.db.Exec(
		`UPDATE execution_leases SET expires_at=?,updated_at=? WHERE action_key=? AND holder_node_id=?`,
		timeText(now), timeText(now), loadLeaseActionKey(loadID), identity.NodeID,
	)
	return err
}

func (c *ControlPlane) ValidateLoadFailover(placement LoadPlacement) error {
	now := c.now()
	if lease, err := c.GetLoadLease(placement.LoadID); err == nil {
		if lease.HolderNodeID == placement.TargetNodeID && lease.ExpiresAt.After(now) {
			return errors.New("load lease is still active on the current host")
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if observation, err := c.GetLoadObservation(placement.LoadID, placement.TargetNodeID); err == nil {
		if loadObservationFresh(observation, now, loadObservationFailover) {
			return errors.New("current load observation is still fresh")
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

func loadLeaseActionKey(loadID string) string {
	return "load:" + loadID
}
