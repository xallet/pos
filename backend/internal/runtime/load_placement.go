package runtime

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

const runtimeInventoryFreshness = 2 * time.Minute

func (c *ControlPlane) PlanLoadPlacement(
	load Manifest,
	driver *Driver,
	input LoadPlacementInput,
) (LoadPlacement, error) {
	if input.GuestComputerID != "" {
		return c.PlanGuestLoadPlacement(load, driver, input.GuestComputerID)
	}
	entity, err := c.GetEntity()
	if err != nil {
		return LoadPlacement{}, err
	}
	inventories, err := c.ListHostRuntimeInventories()
	if err != nil {
		return LoadPlacement{}, err
	}
	type candidate struct {
		node   NodeRecord
		engine EngineInventory
		reason string
	}
	candidates := []candidate{}
	for _, inventory := range inventories {
		if inventory.EntityID != entity.ID || time.Since(inventory.ObservedAt) > runtimeInventoryFreshness {
			continue
		}
		node, ok := c.store.GetNode(inventory.NodeID)
		if !ok || !nodeHasRole(node, NodeRoleHost) ||
			(node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted) {
			continue
		}
		if input.PreferredNodeID != "" && node.NodeID != input.PreferredNodeID {
			continue
		}
		if loadPlacementNodeExcluded(node.NodeID, input) {
			continue
		}
		available := map[EngineID]EngineInventory{}
		for _, engine := range inventory.Engines {
			if engine.Available {
				available[engine.EngineID] = cloneEngineInventory(engine)
			}
		}
		engine, reason, selectErr := selectEngine(PocketItem{
			Image: driver.Image,
			Extension: PocketItemExtension{
				Engine: cloneEnginePlacement(driver.Engine),
			},
		}, available)
		if selectErr == nil {
			candidates = append(candidates, candidate{node: node, engine: engine, reason: reason})
		}
	}
	if len(candidates) == 0 {
		return LoadPlacement{}, errors.New("no trusted host has a fresh compatible runtime inventory")
	}
	sort.Slice(candidates, func(i, j int) bool {
		left, right := candidates[i].node, candidates[j].node
		if left.TrustLevel != right.TrustLevel {
			return left.TrustLevel == NodeTrustTrusted
		}
		if !left.LastSeen.Equal(right.LastSeen) {
			return left.LastSeen.After(right.LastSeen)
		}
		return left.NodeID < right.NodeID
	})
	selected := candidates[0]
	now := time.Now().UTC()
	placement := LoadPlacement{
		LoadID:       load.ID,
		PocketID:     c.store.PocketIDForLoad(load.ID),
		ServiceID:    load.ServiceID,
		EntityID:     entity.ID,
		TargetNodeID: selected.node.NodeID,
		EngineID:     selected.engine.EngineID,
		Revision:     1,
		Status:       LoadPlacementPlanned,
		Reason:       selected.reason,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if existing, getErr := c.GetLoadPlacement(load.ID); getErr == nil {
		placement.Revision = existing.Revision + 1
		placement.CreatedAt = existing.CreatedAt
	}
	if err := c.applyLoadPlacement(placement); err != nil {
		return LoadPlacement{}, err
	}
	c.audit(entity.ID, "LOAD_PLACEMENT_UPDATED", load.ID, map[string]any{
		"targetNodeId":    placement.TargetNodeID,
		"guestComputerId": placement.GuestComputerID,
		"engineId":        placement.EngineID,
		"revision":        placement.Revision,
	})
	c.control("LOAD_PLACEMENT_UPDATED", entity.ID, map[string]any{"loadId": load.ID})
	return placement, nil
}

// PlanGuestLoadPlacement selects only the trusted host node bound to the
// requested guest Computer. It does not fall back to another compatible host:
// choosing a different Computer is a separate placement decision.
func (c *ControlPlane) PlanGuestLoadPlacement(load Manifest, driver *Driver, guestComputerID string) (LoadPlacement, error) {
	if driver == nil || driver.Kind != DriverOCI {
		return LoadPlacement{}, errors.New("guest placement requires an OCI runtime definition")
	}
	guestComputerID = strings.TrimSpace(guestComputerID)
	if guestComputerID == "" {
		return LoadPlacement{}, errors.New("guest Computer id is required")
	}
	entity, err := c.GetEntity()
	if err != nil {
		return LoadPlacement{}, err
	}
	guest, guestInventory, err := c.guestComputerInventory(guestComputerID)
	if err != nil {
		return LoadPlacement{}, err
	}
	available := map[EngineID]EngineInventory{}
	for _, inventory := range guestInventory.Engines {
		if inventory.Available {
			available[inventory.EngineID] = cloneEngineInventory(inventory)
		}
	}
	selected, reason, err := selectEngine(PocketItem{
		Image:     driver.Image,
		Extension: PocketItemExtension{Engine: cloneEnginePlacement(driver.Engine)},
	}, available)
	if err != nil {
		return LoadPlacement{}, fmt.Errorf("guest Computer OCI placement: %w", err)
	}
	resolved, err := resolveOCIContainerRuntime(guestInventory, selected.EngineID)
	if err != nil {
		return LoadPlacement{}, err
	}
	resolved.GuestComputerID = guest.ID
	node, found := c.store.GetNode(resolved.ComputerNodeID)
	if !found || node.EntityID != entity.ID || !nodeHasRole(node, NodeRoleHost) || node.TrustLevel != NodeTrustTrusted {
		return LoadPlacement{}, errors.New("guest Computer is not bound to a trusted host in this entity")
	}
	now := time.Now().UTC()
	placement := LoadPlacement{
		LoadID:          load.ID,
		PocketID:        c.store.PocketIDForLoad(load.ID),
		ServiceID:       load.ServiceID,
		EntityID:        entity.ID,
		TargetNodeID:    node.NodeID,
		GuestComputerID: guestComputerID,
		EngineID:        resolved.EngineID,
		Revision:        1,
		Status:          LoadPlacementPlanned,
		Reason:          "selected trusted guest Computer OCI runtime: " + reason,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if existing, getErr := c.GetLoadPlacement(load.ID); getErr == nil {
		placement.Revision = existing.Revision + 1
		placement.CreatedAt = existing.CreatedAt
	}
	if err := c.applyLoadPlacement(placement); err != nil {
		return LoadPlacement{}, err
	}
	if pocketID, item, found := c.store.loadPocketContext(load.ID); found && item.Kind == PocketItemContainer {
		_, _ = c.store.SetPocketItemContainerRuntime(pocketID, item.ID, resolved)
	}
	c.audit(entity.ID, "LOAD_PLACEMENT_UPDATED", load.ID, map[string]any{
		"targetNodeId": node.NodeID, "guestComputerId": guestComputerID, "engineId": resolved.EngineID, "revision": placement.Revision,
	})
	c.control("LOAD_PLACEMENT_UPDATED", entity.ID, map[string]any{"loadId": load.ID})
	return placement, nil
}

func loadPlacementNodeExcluded(nodeID string, input LoadPlacementInput) bool {
	if input.ExcludeNodeID == nodeID {
		return true
	}
	for _, excluded := range input.ExcludeNodeIDs {
		if excluded == nodeID {
			return true
		}
	}
	return false
}

func (c *ControlPlane) applyLoadPlacement(value LoadPlacement) error {
	if value.LoadID == "" {
		value.LoadID = value.LoadID
	}
	if value.PocketID == "" {
		value.PocketID = c.store.PocketIDForLoad(value.LoadID)
	}
	node, ok := c.store.GetNode(value.TargetNodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if value.EntityID == "" || node.EntityID != value.EntityID || !nodeHasRole(node, NodeRoleHost) {
		return errors.New("load placement target must be a host node in the entity")
	}
	_, err := c.db.Exec(
		`INSERT INTO load_placements(load_id,service_id,entity_id,target_node_id,guest_computer_id,engine_id,revision,status,reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(load_id) DO UPDATE SET service_id=excluded.service_id,entity_id=excluded.entity_id,target_node_id=excluded.target_node_id,guest_computer_id=excluded.guest_computer_id,engine_id=excluded.engine_id,revision=excluded.revision,status=excluded.status,reason=excluded.reason,updated_at=excluded.updated_at`,
		value.LoadID,
		value.ServiceID,
		value.EntityID,
		value.TargetNodeID,
		value.GuestComputerID,
		value.EngineID,
		value.Revision,
		value.Status,
		value.Reason,
		timeText(value.CreatedAt),
		timeText(value.UpdatedAt),
	)
	return err
}

func (c *ControlPlane) GetLoadPlacement(loadID string) (LoadPlacement, error) {
	var value LoadPlacement
	var created, updated string
	err := c.db.QueryRow(
		`SELECT load_id,service_id,entity_id,target_node_id,guest_computer_id,engine_id,revision,status,reason,created_at,updated_at FROM load_placements WHERE load_id=?`,
		loadID,
	).Scan(
		&value.LoadID,
		&value.ServiceID,
		&value.EntityID,
		&value.TargetNodeID,
		&value.GuestComputerID,
		&value.EngineID,
		&value.Revision,
		&value.Status,
		&value.Reason,
		&created,
		&updated,
	)
	if err != nil {
		return value, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	value.PocketID = c.store.PocketIDForLoad(value.LoadID)
	return value, nil
}

func (c *ControlPlane) ListLoadPlacements() ([]LoadPlacement, error) {
	rows, err := c.db.Query(`SELECT load_id,service_id,entity_id,target_node_id,guest_computer_id,engine_id,revision,status,reason,created_at,updated_at FROM load_placements ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []LoadPlacement{}
	for rows.Next() {
		var value LoadPlacement
		var created, updated string
		if err := rows.Scan(&value.LoadID, &value.ServiceID, &value.EntityID, &value.TargetNodeID, &value.GuestComputerID, &value.EngineID, &value.Revision, &value.Status, &value.Reason, &created, &updated); err != nil {
			return nil, err
		}
		value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
		value.PocketID = c.store.PocketIDForLoad(value.LoadID)
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *Server) handleLoadPlacement(w http.ResponseWriter, r *http.Request, load Manifest) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		value, err := control.GetLoadPlacement(load.ID)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	case http.MethodPut:
		var input LoadPlacementInput
		if !decodeBody(w, r, &input) {
			return
		}
		driver, err := s.supervisor.driverFor(load)
		if err != nil || driver.Kind != DriverOCI {
			http.Error(w, "load does not have an OCI runtime definition", http.StatusUnprocessableEntity)
			return
		}
		value, err := control.PlanLoadPlacement(load, driver, input)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleLoadObservations(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	values, err := control.ListLoadObservations(load.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, map[string]any{"observations": values}, http.StatusOK)
}

func (s *Server) handleLoadFailover(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	current, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := control.ValidateLoadFailover(current); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	driver, err := s.supervisor.driverFor(load)
	if err != nil || driver.Kind != DriverOCI {
		http.Error(w, "load does not have an OCI runtime definition", http.StatusUnprocessableEntity)
		return
	}
	replacement, err := control.PlanLoadPlacement(
		load, driver, LoadPlacementInput{ExcludeNodeID: current.TargetNodeID},
	)
	if err != nil {
		routingError(w, err)
		return
	}
	control.audit(current.EntityID, "LOAD_FAILOVER_PLANNED", load.ID, map[string]any{
		"previousNodeId": current.TargetNodeID,
		"targetNodeId":   replacement.TargetNodeID,
		"revision":       replacement.Revision,
	})
	writeJSON(w, replacement, http.StatusOK)
}
