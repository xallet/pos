package runtime

import (
	"database/sql"
	"errors"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

const (
	loadLeaseDuration       = 30 * time.Second
	loadObservationFailover = 45 * time.Second
)

func (c *ControlPlane) AssessLoadFailover(loadID string) (LoadFailoverAssessment, error) {
	placement, err := c.GetLoadPlacement(loadID)
	if err != nil {
		return LoadFailoverAssessment{}, err
	}
	assessment := LoadFailoverAssessment{
		LoadID:    loadID,
		Placement: placement,
		CheckedAt: c.now(),
	}
	if err := c.ValidateLoadFailover(placement); err != nil {
		assessment.Reason = err.Error()
		return assessment, nil
	}
	if reason := c.localStorageFailoverReason(loadID); reason != "" {
		assessment.Reason = reason
		return assessment, nil
	}
	if reason := c.localNetworkFailoverReason(loadID); reason != "" {
		assessment.Reason = reason
		return assessment, nil
	}
	assessment.Eligible = true
	assessment.Reason = "current placement is eligible for explicit recovery"
	return assessment, nil
}

// localStorageFailoverReason describes the current XSI portability boundary
// without attempting a placement. Explicit failover always excludes the
// current Computer. A transferable-local Core can move only after an explicit
// snapshot hand-off; other local classes remain non-portable. Provider-owned
// external storage is intentionally not classified as local XSI storage.
func (c *ControlPlane) localStorageFailoverReason(loadID string) string {
	pocketID, item, found := c.store.loadPocketItemContext(loadID)
	if !found || len(item.Uses.Storage) == 0 {
		return ""
	}
	pocket, found := c.store.GetPocketRecord(pocketID)
	if !found {
		return ""
	}
	storage := pocketStorageCores(pocket, item.Uses.Storage)
	storage = localStoragePlacementCores(storage)
	if len(storage) == 0 {
		return ""
	}
	return "failover is blocked: Pocket " + pocketID + " Item " + item.ID + " uses local XSI storage " + strings.Join(storagePlacementCoreNames(storage), ", ") + "; " + storageRelocationRequirement(storage)
}

func (c *ControlPlane) localNetworkFailoverReason(loadID string) string {
	pocketID, item, found := c.store.loadPocketItemContext(loadID)
	if !found || item.Uses.Network == "" {
		return ""
	}
	pocket, found := c.store.GetPocketRecord(pocketID)
	if !found {
		return ""
	}
	network, found := pocketNetworkCore(pocket, item.Uses.Network)
	if !found {
		return ""
	}
	return "failover is blocked: Pocket " + pocketID + " Item " + item.ID + " uses local XNI network " + network.ID + " (" + network.Scope + "); an entity-wide tunnel is required before moving it to another Computer"
}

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
		PocketID:     placement.PocketID,
		EntityID:     placement.EntityID,
		HolderNodeID: identity.NodeID,
		Token:        routingID("wlease"),
		ExpiresAt:    now.Add(loadLeaseDuration),
		UpdatedAt:    now,
	}
	actionKey := loadLeaseActionKey(loadID)
	acquired, err := c.executionLeaseRepository().ClaimExecutionLease(packagekernel.ExecutionLease{ActionKey: actionKey, HolderNodeID: value.HolderNodeID, Token: value.Token, ExpiresAt: value.ExpiresAt, UpdatedAt: value.UpdatedAt}, now)
	if err != nil {
		return LoadLease{}, false, err
	}
	if !acquired {
		current, getErr := c.executionLeaseRepository().GetExecutionLease(actionKey)
		if getErr != nil {
			return LoadLease{}, false, getErr
		}
		return c.loadLeaseView(loadID, current), false, nil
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
	lease, err := c.executionLeaseRepository().GetExecutionLease(loadLeaseActionKey(loadID))
	if err != nil {
		return LoadLease{LoadID: loadID}, err
	}
	return c.loadLeaseView(loadID, lease), nil
}

func (c *ControlPlane) ReleaseLoadLease(loadID string) error {
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	return c.executionLeaseRepository().ReleaseExecutionLease(loadLeaseActionKey(loadID), identity.NodeID, c.now())
}

func (c *ControlPlane) loadLeaseView(loadID string, lease packagekernel.ExecutionLease) LoadLease {
	value := LoadLease{LoadID: loadID, HolderNodeID: lease.HolderNodeID, Token: lease.Token, ExpiresAt: lease.ExpiresAt, UpdatedAt: lease.UpdatedAt}
	if placement, getErr := c.GetLoadPlacement(loadID); getErr == nil {
		value.EntityID = placement.EntityID
		value.PocketID = placement.PocketID
	}
	return value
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
	if inventory, err := c.GetHostRuntimeInventory(placement.TargetNodeID); err == nil {
		// A fresh Computer report can prove that the placed runtime is no
		// longer usable. Once its execution lease has expired, that is enough
		// to allow the explicit failover action even if the host itself is
		// still reachable and publishing observations.
		if !inventoryHasReadyPlacement(inventory, placement) {
			return nil
		}
		if runtimeInventoryObservedFresh(inventory.ObservedAt, now) {
			return errors.New("current host runtime inventory is still fresh")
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
	return nil
}

func inventoryHasReadyEngine(inventory HostRuntimeInventory, engineID EngineID) bool {
	for _, engine := range inventory.Engines {
		if engine.EngineID == engineID {
			return engineReadyForPlacement(engine)
		}
	}
	return false
}

func inventoryHasReadyPlacement(inventory HostRuntimeInventory, placement LoadPlacement) bool {
	if placement.PackageID != "" {
		pkg, reason := findWorkerPlacementPackage(inventory, &Driver{Kind: DriverProcess, Package: placement.PackageID})
		return pkg.ID != "" && reason != ""
	}
	return inventoryHasReadyEngine(inventory, placement.EngineID)
}

func loadLeaseActionKey(loadID string) string {
	return "load:" + loadID
}
