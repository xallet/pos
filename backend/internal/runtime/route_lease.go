package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const routeLeaseDuration = 90 * time.Second

func (c *PocketController) refreshRouteLeases(record PocketRuntimeRecord) error {
	control := c.store.ControlPlane()
	if control == nil || len(record.Plan.Routes) == 0 {
		return nil
	}
	entity, err := control.GetEntity()
	if err != nil {
		// A local-only Store may not have an entity control plane yet. Route
		// listeners still work there; leases begin once the entity is configured.
		return nil
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	now := control.now()
	keep := make(map[string]bool, len(record.Plan.Routes))
	for _, route := range record.Plan.Routes {
		key := routeLeaseKey(record.ID, route)
		keep[key] = true
		if err := control.UpsertRouteLease(RouteLease{
			ID:           routeLeaseID(record.ID, route),
			EntityID:     entity.ID,
			PocketID:     record.ID,
			RouteKey:     key,
			SourceNodeID: identity.NodeID,
			TargetNodeID: identity.NodeID,
			Network:      route.Network,
			FromService:  route.FromService,
			ToService:    route.ToService,
			Endpoint:     route.Endpoint,
			Hostname:     route.Hostname,
			Protocol:     route.Protocol,
			Visibility:   route.Visibility,
			GatewayPort:  route.GatewayPort,
			BackendPorts: append([]int(nil), route.BackendPorts...),
			Revision:     record.Revision,
			Status:       RouteLeaseActive,
			ExpiresAt:    now.Add(routeLeaseDuration),
			CreatedAt:    now,
			UpdatedAt:    now,
		}); err != nil {
			return err
		}
	}
	return control.ReleasePocketRouteLeases(record.ID, keep)
}

func (c *PocketController) releaseRouteLeases(pocketID string) error {
	control := c.store.ControlPlane()
	if control == nil {
		return nil
	}
	return control.ReleasePocketRouteLeases(pocketID, nil)
}

// RefreshDistributedRouteLeases derives entity-visible peer routes only from
// explicit per-Item placements. A Pocket document names intent; a route is
// usable only after both its consumer and provider Loads have been placed on
// known Computers. The consumer Computer is the lease source and renews its
// own routes, so a disconnected consumer cannot keep a stale route alive.
func (c *ControlPlane) RefreshDistributedRouteLeases(pocketID string) error {
	pocket, found := c.store.GetPocketRecord(strings.TrimSpace(pocketID))
	if !found || !pocketCompositionDistributed(pocket.Composition) {
		return nil
	}
	entity, err := c.GetEntity()
	if err != nil {
		return err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	placements, err := c.ListLoadPlacements()
	if err != nil {
		return err
	}
	placementByLoadID := make(map[string]LoadPlacement, len(placements))
	for _, placement := range placements {
		placementByLoadID[placement.LoadID] = placement
	}
	items := make(map[string]PocketItem, len(pocket.Items))
	for _, item := range pocket.Items {
		items[item.ID] = item
	}
	domain := strings.TrimSpace(pocket.Composition.Domain)
	if domain == "" {
		domain = strings.TrimSpace(pocket.Name)
		if domain == "" {
			domain = pocket.PocketID
		}
		domain += ".xt"
	}
	now := c.now()
	keep := map[string]bool{}
	for _, consumer := range pocket.Items {
		if consumer.Kind != PocketItemContainer {
			continue
		}
		for _, consumerLoadID := range consumer.LoadIDs {
			consumerPlacement, placed := placementByLoadID[consumerLoadID]
			if !placed || consumerPlacement.EntityID != entity.ID || consumerPlacement.TargetNodeID != identity.NodeID {
				continue
			}
			// The portable Item desired state is not enough here: Pocket actions
			// update the local materialized Load's desired state. A stopped
			// consumer must release its routes even while its placement record is
			// retained for later restart.
			consumerState, found := c.store.Get(consumerLoadID)
			if !found || consumerState.DesiredStatus != StatusRunning {
				continue
			}
			for _, connection := range consumer.Connects {
				provider, exists := items[connection.Item]
				if !exists || provider.Kind != PocketItemContainer || len(provider.LoadIDs) != 1 {
					return fmt.Errorf("distributed Item %s connection to %s has no single container provider", consumer.ID, connection.Item)
				}
				providerPlacement, placed := placementByLoadID[provider.LoadIDs[0]]
				if !placed || providerPlacement.EntityID != entity.ID {
					continue
				}
				if providerPlacement.TargetNodeID == identity.NodeID {
					// Same-Computer connectivity stays behind the local runtime
					// driver; a peer route would only add an unnecessary trust hop.
					continue
				}
				endpoint, exists := provider.Extension.Endpoints[connection.Endpoint]
				if !exists {
					return fmt.Errorf("distributed Item %s connection endpoint %s is not declared by %s", consumer.ID, connection.Endpoint, provider.ID)
				}
				if endpoint.Visibility != "entity" || (endpoint.Protocol != "http" && endpoint.Protocol != "ws") || endpoint.Published <= 0 {
					return fmt.Errorf("distributed Item %s connection to %s.%s requires an entity-visible published http or ws endpoint", consumer.ID, provider.ID, connection.Endpoint)
				}
				// A placement says where a Load should run, not that it is actually
				// serving. Do not give a consumer a route until the exact target
				// Computer has reported this placement revision as fresh and ready.
				// When it disappears or becomes unhealthy, omitting it from keep
				// releases the source-owned route on this pass.
				if !c.distributedProviderRouteReady(provider.LoadIDs[0], providerPlacement, now) {
					continue
				}
				route := PlannedRoute{
					Network: "xni.peer", FromService: consumer.ID, ToService: provider.ID,
					Endpoint: connection.Endpoint, Protocol: endpoint.Protocol, Visibility: endpoint.Visibility,
					Hostname: provider.ID + "." + domain, GatewayPort: endpoint.Published,
				}
				key := routeLeaseKey(pocket.PocketID, route)
				keep[key] = true
				revision := consumerPlacement.Revision*1_000_000 + providerPlacement.Revision
				if err := c.UpsertRouteLease(RouteLease{
					ID: routeLeaseID(pocket.PocketID, route), EntityID: entity.ID, PocketID: pocket.PocketID,
					RouteKey: key, SourceNodeID: identity.NodeID, TargetNodeID: providerPlacement.TargetNodeID,
					Network: route.Network, FromService: route.FromService, ToService: route.ToService,
					Endpoint: route.Endpoint, Hostname: route.Hostname, Protocol: route.Protocol, Visibility: route.Visibility,
					GatewayPort: route.GatewayPort, Revision: revision, Status: RouteLeaseActive,
					ExpiresAt: now.Add(routeLeaseDuration), CreatedAt: now, UpdatedAt: now,
				}); err != nil {
					return err
				}
			}
		}
	}
	return c.ReleasePocketRouteLeasesForSource(pocket.PocketID, identity.NodeID, keep)
}

func (c *ControlPlane) distributedProviderRouteReady(loadID string, placement LoadPlacement, now time.Time) bool {
	observation, err := c.GetLoadObservation(loadID, placement.TargetNodeID)
	if err != nil || observation.EntityID != placement.EntityID ||
		observation.PlacementRevision != placement.Revision ||
		observation.Status != StatusRunning ||
		!loadObservationFresh(observation, now, loadObservationFailover) {
		return false
	}
	// A running Load without a configured health check is usable. A configured
	// check must have become healthy; starting, unknown, and unhealthy states
	// keep the route unavailable rather than turning a failed request into the
	// consumer's first signal that its provider is down.
	return observation.Health.Status == HealthHealthy || observation.Health.Status == HealthNotConfigured
}

func routeLeaseKey(pocketID string, route PlannedRoute) string {
	value := strings.Join([]string{
		pocketID, route.Network, route.FromService, route.ToService,
		route.Endpoint, route.Protocol, route.Visibility,
	}, "\x00")
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func routeLeaseID(pocketID string, route PlannedRoute) string {
	return "rlease_" + routeLeaseKey(pocketID, route)
}

func (c *ControlPlane) UpsertRouteLease(value RouteLease) error {
	if strings.TrimSpace(value.EntityID) == "" || strings.TrimSpace(value.PocketID) == "" || strings.TrimSpace(value.RouteKey) == "" {
		return errors.New("route lease requires entity, pocket, and route identity")
	}
	if value.ID == "" {
		value.ID = "rlease_" + value.RouteKey
	}
	now := c.now()
	if value.CreatedAt.IsZero() {
		value.CreatedAt = now
	}
	if value.UpdatedAt.IsZero() {
		value.UpdatedAt = now
	}
	if value.ExpiresAt.IsZero() {
		value.ExpiresAt = now.Add(routeLeaseDuration)
	}
	if value.Status == "" {
		value.Status = RouteLeaseActive
	}
	_, err := c.db.Exec(`
		INSERT INTO route_leases(
			id,entity_id,pocket_id,route_key,source_node_id,target_node_id,
			network,from_service,to_service,endpoint,hostname,protocol,visibility,
			gateway_port,backend_ports,revision,status,expires_at,created_at,updated_at
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			entity_id=excluded.entity_id,pocket_id=excluded.pocket_id,
			route_key=excluded.route_key,source_node_id=excluded.source_node_id,
			target_node_id=excluded.target_node_id,network=excluded.network,
			from_service=excluded.from_service,to_service=excluded.to_service,
			endpoint=excluded.endpoint,hostname=excluded.hostname,protocol=excluded.protocol,
			visibility=excluded.visibility,gateway_port=excluded.gateway_port,
			backend_ports=excluded.backend_ports,revision=excluded.revision,
			status=excluded.status,expires_at=excluded.expires_at,
			updated_at=excluded.updated_at`,
		value.ID, value.EntityID, value.PocketID, value.RouteKey,
		value.SourceNodeID, value.TargetNodeID, value.Network, value.FromService,
		value.ToService, value.Endpoint, value.Hostname, value.Protocol, value.Visibility,
		value.GatewayPort, jsonText(value.BackendPorts), value.Revision,
		value.Status, timeText(value.ExpiresAt), timeText(value.CreatedAt),
		value.UpdatedAt,
	)
	if err != nil {
		return err
	}
	c.audit(value.EntityID, "ROUTE_LEASE_UPDATED", value.ID, map[string]any{
		"pocketId": value.PocketID, "targetNodeId": value.TargetNodeID,
		"status": value.Status, "revision": value.Revision,
	})
	c.control("ROUTE_LEASE_UPDATED", value.EntityID, map[string]any{"routeLeaseId": value.ID})
	return nil
}

func scanRouteLease(row interface{ Scan(...any) error }) (RouteLease, error) {
	var value RouteLease
	var backendPorts, expires, created, updated string
	err := row.Scan(
		&value.ID, &value.EntityID, &value.PocketID, &value.RouteKey,
		&value.SourceNodeID, &value.TargetNodeID, &value.Network,
		&value.FromService, &value.ToService, &value.Endpoint, &value.Hostname, &value.Protocol,
		&value.Visibility, &value.GatewayPort, &backendPorts, &value.Revision,
		&value.Status, &expires, &created, &updated,
	)
	if err != nil {
		return value, err
	}
	if backendPorts != "" {
		if err := json.Unmarshal([]byte(backendPorts), &value.BackendPorts); err != nil {
			return RouteLease{}, fmt.Errorf("decode route lease backend ports: %w", err)
		}
	}
	value.ExpiresAt, value.CreatedAt, value.UpdatedAt = parseTime(expires), parseTime(created), parseTime(updated)
	if value.Status == RouteLeaseActive && !value.ExpiresAt.After(time.Now().UTC()) {
		value.Status = RouteLeaseExpired
	}
	return value, nil
}

func (c *ControlPlane) GetRouteLease(id string) (RouteLease, error) {
	return scanRouteLease(c.db.QueryRow(`SELECT id,entity_id,pocket_id,route_key,source_node_id,target_node_id,network,from_service,to_service,endpoint,hostname,protocol,visibility,gateway_port,backend_ports,revision,status,expires_at,created_at,updated_at FROM route_leases WHERE id=?`, id))
}

func (c *ControlPlane) ListRouteLeases(pocketID string) ([]RouteLease, error) {
	query := `SELECT id,entity_id,pocket_id,route_key,source_node_id,target_node_id,network,from_service,to_service,endpoint,hostname,protocol,visibility,gateway_port,backend_ports,revision,status,expires_at,created_at,updated_at FROM route_leases`
	args := []any{}
	if pocketID != "" {
		query += " WHERE pocket_id=?"
		args = append(args, pocketID)
	}
	query += " ORDER BY created_at, id"
	rows, err := c.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []RouteLease{}
	for rows.Next() {
		value, err := scanRouteLease(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (c *ControlPlane) ReleasePocketRouteLeases(pocketID string, keep map[string]bool) error {
	return c.releasePocketRouteLeases(pocketID, "", keep)
}

// ReleasePocketRouteLeasesForSource is used by a distributed Pocket source to
// release only its own peer routes. Other Computers may concurrently own
// routes for different Items in the same Pocket.
func (c *ControlPlane) ReleasePocketRouteLeasesForSource(pocketID, sourceNodeID string, keep map[string]bool) error {
	return c.releasePocketRouteLeases(pocketID, sourceNodeID, keep)
}

func (c *ControlPlane) releasePocketRouteLeases(pocketID, sourceNodeID string, keep map[string]bool) error {
	leases, err := c.ListRouteLeases(pocketID)
	if err != nil {
		return err
	}
	now := c.now()
	for _, lease := range leases {
		if sourceNodeID != "" && lease.SourceNodeID != sourceNodeID {
			continue
		}
		if keep[lease.RouteKey] || lease.Status == RouteLeaseReleased {
			continue
		}
		lease.Status = RouteLeaseReleased
		lease.ExpiresAt = now
		lease.UpdatedAt = now
		if _, err := c.db.Exec(`UPDATE route_leases SET status=?,expires_at=?,updated_at=? WHERE id=?`, lease.Status, timeText(now), timeText(now), lease.ID); err != nil {
			return err
		}
		c.audit(lease.EntityID, "ROUTE_LEASE_RELEASED", lease.ID, map[string]any{"pocketId": lease.PocketID})
		c.control("ROUTE_LEASE_UPDATED", lease.EntityID, map[string]any{"routeLeaseId": lease.ID})
	}
	return nil
}

func (c *ControlPlane) applyRouteLease(value RouteLease) error {
	_, err := c.db.Exec(`
		INSERT INTO route_leases(
			id,entity_id,pocket_id,route_key,source_node_id,target_node_id,
			network,from_service,to_service,endpoint,hostname,protocol,visibility,
			gateway_port,backend_ports,revision,status,expires_at,created_at,updated_at
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			entity_id=excluded.entity_id,pocket_id=excluded.pocket_id,
			route_key=excluded.route_key,source_node_id=excluded.source_node_id,
			target_node_id=excluded.target_node_id,network=excluded.network,
			from_service=excluded.from_service,to_service=excluded.to_service,
			endpoint=excluded.endpoint,hostname=excluded.hostname,protocol=excluded.protocol,
			visibility=excluded.visibility,gateway_port=excluded.gateway_port,
			backend_ports=excluded.backend_ports,revision=excluded.revision,
			status=excluded.status,expires_at=excluded.expires_at,
			updated_at=excluded.updated_at`,
		value.ID, value.EntityID, value.PocketID, value.RouteKey,
		value.SourceNodeID, value.TargetNodeID, value.Network, value.FromService,
		value.ToService, value.Endpoint, value.Hostname, value.Protocol, value.Visibility,
		value.GatewayPort, jsonText(value.BackendPorts), value.Revision,
		value.Status, timeText(value.ExpiresAt), timeText(value.CreatedAt),
		value.UpdatedAt,
	)
	return err
}
