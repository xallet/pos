package runtime

import (
	"database/sql"
	"encoding/json"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteAuthorizationStore is the runtime adapter for durable grants and
// routes. The route/grant join is projected as a neutral kernel candidate so
// event policy does not need to know about SQLite.
type sqliteAuthorizationStore struct {
	db *sql.DB
}

var _ packagekernel.AuthorizationStore = (*sqliteAuthorizationStore)(nil)

func (c *ControlPlane) authorizationRepository() packagekernel.AuthorizationStore {
	if c.authorizationStore != nil {
		return c.authorizationStore
	}
	return &sqliteAuthorizationStore{db: c.db}
}

func (s *sqliteAuthorizationStore) ListGrants() ([]packagekernel.Grant, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,name,account_link_id,event_types,allowed_fields,approval,enabled,revoked_at,created_at,updated_at FROM grants ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.Grant{}
	for rows.Next() {
		value, err := scanGrant(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteAuthorizationStore) GetGrant(id string) (packagekernel.Grant, error) {
	return scanGrant(s.db.QueryRow(`SELECT id,entity_id,name,account_link_id,event_types,allowed_fields,approval,enabled,revoked_at,created_at,updated_at FROM grants WHERE id=?`, id))
}

func (s *sqliteAuthorizationStore) PutGrant(value packagekernel.Grant) (packagekernel.Grant, error) {
	_, err := s.db.Exec(`INSERT INTO grants(id,entity_id,name,account_link_id,event_types,allowed_fields,approval,enabled,revoked_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,account_link_id=excluded.account_link_id,event_types=excluded.event_types,allowed_fields=excluded.allowed_fields,approval=excluded.approval,enabled=excluded.enabled,revoked_at=excluded.revoked_at,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.Name, value.AccountLinkID, jsonText(value.EventTypes), jsonText(value.AllowedFields), value.Approval, boolInt(value.Enabled), nullableTimeText(value.RevokedAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	if err != nil {
		return packagekernel.Grant{}, err
	}
	return s.GetGrant(value.ID)
}

func (s *sqliteAuthorizationStore) ListRoutes() ([]packagekernel.Route, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at FROM routes ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.Route{}
	for rows.Next() {
		value, err := scanRoute(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteAuthorizationStore) GetRoute(id string) (packagekernel.Route, error) {
	return scanRoute(s.db.QueryRow(`SELECT id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at FROM routes WHERE id=?`, id))
}

func (s *sqliteAuthorizationStore) PutRoute(value packagekernel.Route) (packagekernel.Route, error) {
	_, err := s.db.Exec(`INSERT INTO routes(id,entity_id,name,account_link_id,event_type,grant_id,target_capability,target_placement,preferred_node_id,enabled,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,event_type=excluded.event_type,grant_id=excluded.grant_id,target_capability=excluded.target_capability,target_placement=excluded.target_placement,preferred_node_id=excluded.preferred_node_id,enabled=excluded.enabled,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.Name, value.AccountLinkID, value.EventType, value.GrantID, value.TargetCapability, value.TargetPlacement, value.PreferredNodeID, boolInt(value.Enabled), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	if err != nil {
		return packagekernel.Route{}, err
	}
	return s.GetRoute(value.ID)
}

func (s *sqliteAuthorizationStore) ListEventRouteCandidates(entityID, accountLinkID string) ([]packagekernel.EventRouteCandidate, error) {
	rows, err := s.db.Query(`SELECT r.id,r.entity_id,r.name,r.account_link_id,r.event_type,r.grant_id,r.target_capability,r.target_placement,r.preferred_node_id,r.enabled,r.created_at,r.updated_at,g.id,g.entity_id,g.name,g.account_link_id,g.event_types,g.allowed_fields,g.approval,g.enabled,g.revoked_at,g.created_at,g.updated_at FROM routes r JOIN grants g ON g.id=r.grant_id WHERE r.entity_id=? AND r.account_link_id=? AND r.enabled=1`, entityID, accountLinkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.EventRouteCandidate{}
	for rows.Next() {
		var route packagekernel.Route
		var grant packagekernel.Grant
		var routeEnabled, grantEnabled int
		var routeCreated, routeUpdated, grantCreated, grantUpdated string
		var grantRevoked sql.NullString
		var eventTypesRaw, fieldsRaw string
		if err := rows.Scan(&route.ID, &route.EntityID, &route.Name, &route.AccountLinkID, &route.EventType, &route.GrantID, &route.TargetCapability, &route.TargetPlacement, &route.PreferredNodeID, &routeEnabled, &routeCreated, &routeUpdated, &grant.ID, &grant.EntityID, &grant.Name, &grant.AccountLinkID, &eventTypesRaw, &fieldsRaw, &grant.Approval, &grantEnabled, &grantRevoked, &grantCreated, &grantUpdated); err != nil {
			return nil, err
		}
		route.Enabled = routeEnabled != 0
		route.CreatedAt, route.UpdatedAt = parseTime(routeCreated), parseTime(routeUpdated)
		grant.Enabled = grantEnabled != 0
		grant.RevokedAt = parseNullableTime(grantRevoked)
		grant.CreatedAt, grant.UpdatedAt = parseTime(grantCreated), parseTime(grantUpdated)
		_ = json.Unmarshal([]byte(eventTypesRaw), &grant.EventTypes)
		_ = json.Unmarshal([]byte(fieldsRaw), &grant.AllowedFields)
		values = append(values, packagekernel.EventRouteCandidate{Route: route, Grant: grant})
	}
	return values, rows.Err()
}
