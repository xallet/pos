package runtime

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteRouteLeaseStore struct {
	db *sql.DB
}

var _ packagekernel.RouteLeaseStore = (*sqliteRouteLeaseStore)(nil)

func (c *ControlPlane) routeLeaseRepository() packagekernel.RouteLeaseStore {
	if c.routeLeaseStore != nil {
		return c.routeLeaseStore
	}
	return &sqliteRouteLeaseStore{db: c.db}
}

func (s *sqliteRouteLeaseStore) GetRouteLease(id string) (packagekernel.RouteLease, error) {
	return scanRouteLeaseStore(s.db.QueryRow(routeLeaseSelect+` WHERE id=?`, id))
}

func (s *sqliteRouteLeaseStore) ListRouteLeases(pocketID string) ([]packagekernel.RouteLease, error) {
	query := routeLeaseSelect
	args := []any{}
	if strings.TrimSpace(pocketID) != "" {
		query += " WHERE pocket_id=?"
		args = append(args, pocketID)
	}
	query += " ORDER BY created_at, id"
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.RouteLease{}
	for rows.Next() {
		value, err := scanRouteLeaseStore(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteRouteLeaseStore) PutRouteLease(value packagekernel.RouteLease) error {
	_, err := s.db.Exec(`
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

const routeLeaseSelect = `SELECT id,entity_id,pocket_id,route_key,source_node_id,target_node_id,network,from_service,to_service,endpoint,hostname,protocol,visibility,gateway_port,backend_ports,revision,status,expires_at,created_at,updated_at FROM route_leases`

func scanRouteLeaseStore(row rowScanner) (packagekernel.RouteLease, error) {
	var value packagekernel.RouteLease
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
			return packagekernel.RouteLease{}, fmt.Errorf("decode route lease backend ports: %w", err)
		}
	}
	value.ExpiresAt, value.CreatedAt, value.UpdatedAt = parseTime(expires), parseTime(created), parseTime(updated)
	return value, nil
}
