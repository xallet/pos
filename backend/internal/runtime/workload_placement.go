package runtime

import (
	"errors"
	"net/http"
	"sort"
	"time"
)

const runtimeInventoryFreshness = 2 * time.Minute

func (c *ControlPlane) PlanWorkloadPlacement(
	workload Manifest,
	driver *Driver,
	input WorkloadPlacementInput,
) (WorkloadPlacement, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return WorkloadPlacement{}, err
	}
	inventories, err := c.ListHostRuntimeInventories()
	if err != nil {
		return WorkloadPlacement{}, err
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
		if workloadPlacementNodeExcluded(node.NodeID, input) {
			continue
		}
		available := map[EngineID]EngineInventory{}
		for _, engine := range inventory.Engines {
			if engine.Available {
				available[engine.EngineID] = cloneEngineInventory(engine)
			}
		}
		engine, reason, selectErr := selectEngine(ApplicationService{
			Image: driver.Image,
			Extension: ApplicationServiceExtension{
				Engine: cloneEnginePlacement(driver.Engine),
			},
		}, available)
		if selectErr == nil {
			candidates = append(candidates, candidate{node: node, engine: engine, reason: reason})
		}
	}
	if len(candidates) == 0 {
		return WorkloadPlacement{}, errors.New("no trusted host has a fresh compatible runtime inventory")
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
	placement := WorkloadPlacement{
		WorkloadID:   workload.ID,
		LoadID:       workload.ID,
		PocketID:     workload.ID,
		ServiceID:    workload.ServiceID,
		EntityID:     entity.ID,
		TargetNodeID: selected.node.NodeID,
		EngineID:     selected.engine.EngineID,
		Revision:     1,
		Status:       WorkloadPlacementPlanned,
		Reason:       selected.reason,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if existing, getErr := c.GetWorkloadPlacement(workload.ID); getErr == nil {
		placement.Revision = existing.Revision + 1
		placement.CreatedAt = existing.CreatedAt
	}
	if err := c.applyWorkloadPlacement(placement); err != nil {
		return WorkloadPlacement{}, err
	}
	c.audit(entity.ID, "WORKLOAD_PLACEMENT_UPDATED", workload.ID, map[string]any{
		"targetNodeId": placement.TargetNodeID,
		"engineId":     placement.EngineID,
		"revision":     placement.Revision,
	})
	c.control("WORKLOAD_PLACEMENT_UPDATED", entity.ID, map[string]any{"workloadId": workload.ID})
	return placement, nil
}

func workloadPlacementNodeExcluded(nodeID string, input WorkloadPlacementInput) bool {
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

func (c *ControlPlane) applyWorkloadPlacement(value WorkloadPlacement) error {
	if value.LoadID == "" {
		value.LoadID = value.WorkloadID
	}
	if value.PocketID == "" {
		value.PocketID = value.WorkloadID
	}
	node, ok := c.store.GetNode(value.TargetNodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if value.EntityID == "" || node.EntityID != value.EntityID || !nodeHasRole(node, NodeRoleHost) {
		return errors.New("workload placement target must be a host node in the entity")
	}
	_, err := c.db.Exec(
		`INSERT INTO workload_placements(workload_id,service_id,entity_id,target_node_id,engine_id,revision,status,reason,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(workload_id) DO UPDATE SET service_id=excluded.service_id,entity_id=excluded.entity_id,target_node_id=excluded.target_node_id,engine_id=excluded.engine_id,revision=excluded.revision,status=excluded.status,reason=excluded.reason,updated_at=excluded.updated_at`,
		value.WorkloadID,
		value.ServiceID,
		value.EntityID,
		value.TargetNodeID,
		value.EngineID,
		value.Revision,
		value.Status,
		value.Reason,
		timeText(value.CreatedAt),
		timeText(value.UpdatedAt),
	)
	return err
}

func (c *ControlPlane) GetWorkloadPlacement(workloadID string) (WorkloadPlacement, error) {
	var value WorkloadPlacement
	var created, updated string
	err := c.db.QueryRow(
		`SELECT workload_id,service_id,entity_id,target_node_id,engine_id,revision,status,reason,created_at,updated_at FROM workload_placements WHERE workload_id=?`,
		workloadID,
	).Scan(
		&value.WorkloadID,
		&value.ServiceID,
		&value.EntityID,
		&value.TargetNodeID,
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
	value.LoadID = value.WorkloadID
	value.PocketID = value.WorkloadID
	return value, nil
}

func (c *ControlPlane) ListWorkloadPlacements() ([]WorkloadPlacement, error) {
	rows, err := c.db.Query(`SELECT workload_id,service_id,entity_id,target_node_id,engine_id,revision,status,reason,created_at,updated_at FROM workload_placements ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []WorkloadPlacement{}
	for rows.Next() {
		var value WorkloadPlacement
		var created, updated string
		if err := rows.Scan(&value.WorkloadID, &value.ServiceID, &value.EntityID, &value.TargetNodeID, &value.EngineID, &value.Revision, &value.Status, &value.Reason, &created, &updated); err != nil {
			return nil, err
		}
		value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
		value.LoadID = value.WorkloadID
		value.PocketID = value.WorkloadID
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *Server) handleWorkloadPlacement(w http.ResponseWriter, r *http.Request, workload Manifest) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		value, err := control.GetWorkloadPlacement(workload.ID)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	case http.MethodPut:
		var input WorkloadPlacementInput
		if !decodeBody(w, r, &input) {
			return
		}
		driver, err := s.supervisor.driverFor(workload)
		if err != nil || driver.Kind != DriverOCI {
			http.Error(w, "workload does not have an OCI runtime definition", http.StatusUnprocessableEntity)
			return
		}
		value, err := control.PlanWorkloadPlacement(workload, driver, input)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleWorkloadObservations(w http.ResponseWriter, r *http.Request, workload Manifest) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	values, err := control.ListWorkloadObservations(workload.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, map[string]any{"observations": values}, http.StatusOK)
}

func (s *Server) handleWorkloadFailover(w http.ResponseWriter, r *http.Request, workload Manifest) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	current, err := control.GetWorkloadPlacement(workload.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := control.ValidateWorkloadFailover(current); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	driver, err := s.supervisor.driverFor(workload)
	if err != nil || driver.Kind != DriverOCI {
		http.Error(w, "workload does not have an OCI runtime definition", http.StatusUnprocessableEntity)
		return
	}
	replacement, err := control.PlanWorkloadPlacement(
		workload, driver, WorkloadPlacementInput{ExcludeNodeID: current.TargetNodeID},
	)
	if err != nil {
		routingError(w, err)
		return
	}
	control.audit(current.EntityID, "WORKLOAD_FAILOVER_PLANNED", workload.ID, map[string]any{
		"previousNodeId": current.TargetNodeID,
		"targetNodeId":   replacement.TargetNodeID,
		"revision":       replacement.Revision,
	})
	writeJSON(w, replacement, http.StatusOK)
}
