package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"sort"
	"time"
)

func (c *ControlPlane) PublishLocalRuntimeInventory(engines []EngineInventory) (HostRuntimeInventory, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	capabilities := []string{"runtime.oci"}
	displayProbe := probeHostRuntimeDisplay()
	capabilities = append(capabilities, displayProbe.NodeCapabilities()...)
	roles := []NodeRole{NodeRoleHost, NodeRoleSync}
	placement := NodePlacementDevice
	platform := runtime.GOOS
	syncCursor := ""
	for _, engine := range engines {
		if engine.Available {
			capabilities = append(capabilities, "runtime.oci."+string(engine.EngineID))
		}
	}
	if existing, ok := c.store.GetNode(identity.NodeID); ok {
		if existing.EntityID != entity.ID {
			return HostRuntimeInventory{}, errors.New("local node belongs to another entity")
		}
		capabilities = append(capabilities, existing.Capabilities...)
		roles = append(roles, existing.Roles...)
		placement = existing.Placement
		if existing.Platform != "" {
			platform = existing.Platform
		}
		syncCursor = existing.SyncCursor
	}
	if _, err := c.store.UpsertNode(NodeRecordInput{
		NodeID:       identity.NodeID,
		EntityID:     entity.ID,
		Role:         NodeRoleHost,
		Roles:        roles,
		Placement:    placement,
		Platform:     platform,
		Capabilities: uniqueSortedStrings(capabilities),
		PublicKey:    identity.PublicKey,
		TrustLevel:   NodeTrustTrusted,
		SyncCursor:   syncCursor,
	}); err != nil {
		return HostRuntimeInventory{}, err
	}
	observedAt := time.Now().UTC()
	value := HostRuntimeInventory{
		NodeID:       identity.NodeID,
		EntityID:     entity.ID,
		Engines:      cloneEngineInventories(engines),
		DisplayProbe: displayProbe,
		ObservedAt:   observedAt,
	}
	if err := c.applyHostRuntimeInventory(value); err != nil {
		return HostRuntimeInventory{}, err
	}
	c.audit(entity.ID, "HOST_RUNTIME_INVENTORY_UPDATED", identity.NodeID, map[string]any{"engineCount": len(engines)})
	c.control("HOST_RUNTIME_INVENTORY_UPDATED", entity.ID, map[string]any{"nodeId": identity.NodeID})
	return cloneHostRuntimeInventory(value), nil
}

func (c *ControlPlane) applyHostRuntimeInventory(value HostRuntimeInventory) error {
	node, ok := c.store.GetNode(value.NodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if value.EntityID == "" || node.EntityID != value.EntityID || !nodeHasRole(node, NodeRoleHost) {
		return errors.New("runtime inventory must belong to a host node in the entity")
	}
	payload, err := json.Marshal(value.Engines)
	if err != nil {
		return err
	}
	displayPayload, err := json.Marshal(value.DisplayProbe)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(
		`INSERT INTO host_runtime_inventories(node_id,entity_id,engines,display,observed_at) VALUES(?,?,?,?,?) ON CONFLICT(node_id) DO UPDATE SET entity_id=excluded.entity_id,engines=excluded.engines,display=excluded.display,observed_at=excluded.observed_at`,
		value.NodeID,
		value.EntityID,
		string(payload),
		string(displayPayload),
		timeText(value.ObservedAt),
	)
	return err
}

func (c *ControlPlane) GetHostRuntimeInventory(nodeID string) (HostRuntimeInventory, error) {
	var value HostRuntimeInventory
	var engines, displayPayload, observed string
	err := c.db.QueryRow(
		`SELECT node_id,entity_id,engines,display,observed_at FROM host_runtime_inventories WHERE node_id=?`,
		nodeID,
	).Scan(&value.NodeID, &value.EntityID, &engines, &displayPayload, &observed)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal([]byte(engines), &value.Engines); err != nil {
		return HostRuntimeInventory{}, err
	}
	if displayPayload != "" {
		if err := json.Unmarshal([]byte(displayPayload), &value.DisplayProbe); err != nil {
			return HostRuntimeInventory{}, err
		}
	}
	value.ObservedAt = parseTime(observed)
	return value, nil
}

func (c *ControlPlane) ListHostRuntimeInventories() ([]HostRuntimeInventory, error) {
	rows, err := c.db.Query(`SELECT node_id,entity_id,engines,display,observed_at FROM host_runtime_inventories ORDER BY node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []HostRuntimeInventory{}
	for rows.Next() {
		var value HostRuntimeInventory
		var engines, displayPayload, observed string
		if err := rows.Scan(&value.NodeID, &value.EntityID, &engines, &displayPayload, &observed); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(engines), &value.Engines); err != nil {
			return nil, err
		}
		if displayPayload != "" {
			if err := json.Unmarshal([]byte(displayPayload), &value.DisplayProbe); err != nil {
				return nil, err
			}
		}
		value.ObservedAt = parseTime(observed)
		values = append(values, value)
	}
	return values, rows.Err()
}

func cloneEngineInventories(values []EngineInventory) []EngineInventory {
	out := make([]EngineInventory, len(values))
	for index, value := range values {
		out[index] = cloneEngineInventory(value)
	}
	sort.Slice(out, func(i, j int) bool { return enginePriority(out[i].EngineID) < enginePriority(out[j].EngineID) })
	return out
}

func cloneHostRuntimeInventory(value HostRuntimeInventory) HostRuntimeInventory {
	display := value.DisplayProbe
	display.Capabilities = append([]string{}, value.DisplayProbe.Capabilities...)
	value.Engines = cloneEngineInventories(value.Engines)
	value.DisplayProbe = display
	return value
}

func (s *Server) handleRuntimeInventories(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	values, err := control.ListHostRuntimeInventories()
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, map[string]any{"inventories": values}, http.StatusOK)
}

func (s *Server) handleLocalRuntimeInventory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	value, err := s.PublishLocalRuntimeInventory(r.Context())
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, value, http.StatusOK)
}

func (s *Server) PublishLocalRuntimeInventory(ctx context.Context) (HostRuntimeInventory, error) {
	control, ok := s.routing()
	if !ok {
		return HostRuntimeInventory{}, ErrControlPlaneNotConfigured
	}
	value, err := control.PublishLocalRuntimeInventory(s.engines.ProbeAll(ctx))
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	if err := s.publishRemoteWorkloadEndpoint(control, value.NodeID); err != nil {
		return HostRuntimeInventory{}, err
	}
	return value, nil
}

func (s *Server) publishRemoteWorkloadEndpoint(control *ControlPlane, nodeID string) error {
	if s.controlAdvertiseURL == "" {
		return nil
	}
	enabled := true
	if _, err := control.UpsertEndpoint(nodeID, NodeEndpointInput{
		ID:         "ep-runtime-control-" + nodeID,
		Capability: "runtime.workload.control",
		URL:        s.controlAdvertiseURL + "/api/remote-workloads",
		Enabled:    &enabled,
	}); err != nil {
		return err
	}
	if _, err := control.UpsertEndpoint(nodeID, NodeEndpointInput{
		ID:         "ep-sync-control-" + nodeID,
		Capability: "sync.control",
		URL:        s.controlAdvertiseURL + "/api/replication/events",
		Enabled:    &enabled,
	}); err != nil {
		return err
	}
	return nil
}
