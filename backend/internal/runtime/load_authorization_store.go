package runtime

import (
	"database/sql"
	"encoding/json"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteLoadAuthorizationStore is the runtime persistence adapter for
// load/pocket grants and approvals. It contains SQL mechanics only; policy
// and coordinator authority remain in the control plane.
type sqliteLoadAuthorizationStore struct {
	db *sql.DB
}

var _ packagekernel.LoadAuthorizationStore = (*sqliteLoadAuthorizationStore)(nil)

func (c *ControlPlane) loadAuthorizationRepository() packagekernel.LoadAuthorizationStore {
	if c.loadAuthorizationStore != nil {
		return c.loadAuthorizationStore
	}
	return &sqliteLoadAuthorizationStore{db: c.db}
}

func (s *sqliteLoadAuthorizationStore) ListLoadGrants() ([]packagekernel.LoadGrant, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,name,service_id,load_id,pocket_id,target_node_id,actions,approval,enabled,revoked_at,created_at,updated_at FROM load_grants ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.LoadGrant{}
	for rows.Next() {
		value, err := scanLoadGrant(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteLoadAuthorizationStore) GetLoadGrant(id string) (packagekernel.LoadGrant, error) {
	return scanLoadGrant(s.db.QueryRow(`SELECT id,entity_id,name,service_id,load_id,pocket_id,target_node_id,actions,approval,enabled,revoked_at,created_at,updated_at FROM load_grants WHERE id=?`, id))
}

func (s *sqliteLoadAuthorizationStore) PutLoadGrant(value packagekernel.LoadGrant) error {
	_, err := s.db.Exec(`INSERT INTO load_grants(id,entity_id,name,service_id,load_id,pocket_id,target_node_id,actions,approval,enabled,revoked_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,service_id=excluded.service_id,load_id=excluded.load_id,pocket_id=excluded.pocket_id,target_node_id=excluded.target_node_id,actions=excluded.actions,approval=excluded.approval,enabled=excluded.enabled,revoked_at=excluded.revoked_at,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.Name, value.ServiceID, value.LoadID, value.PocketID, value.TargetNodeID, jsonText(value.Actions), value.Approval, boolInt(value.Enabled), nullableTimeText(value.RevokedAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	return err
}

func (s *sqliteLoadAuthorizationStore) FindLoadApproval(grantID, loadID string, revision int, action string) (packagekernel.LoadApproval, error) {
	var id string
	if err := s.db.QueryRow(`SELECT id FROM load_approvals WHERE grant_id=? AND load_id=? AND placement_revision=? AND action=? ORDER BY created_at DESC LIMIT 1`, grantID, loadID, revision, action).Scan(&id); err != nil {
		return packagekernel.LoadApproval{}, err
	}
	return s.GetLoadApproval(id)
}

func (s *sqliteLoadAuthorizationStore) ListLoadApprovals() ([]packagekernel.LoadApproval, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,grant_id,load_id,pocket_id,service_id,target_node_id,placement_revision,action,status,requested_by_node_id,approved_by_node_id,created_at,updated_at FROM load_approvals ORDER BY created_at,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.LoadApproval{}
	for rows.Next() {
		value, err := scanLoadApproval(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteLoadAuthorizationStore) GetLoadApproval(id string) (packagekernel.LoadApproval, error) {
	return scanLoadApproval(s.db.QueryRow(`SELECT id,entity_id,grant_id,load_id,pocket_id,service_id,target_node_id,placement_revision,action,status,requested_by_node_id,approved_by_node_id,created_at,updated_at FROM load_approvals WHERE id=?`, id))
}

func (s *sqliteLoadAuthorizationStore) PutLoadApproval(value packagekernel.LoadApproval) error {
	_, err := s.db.Exec(`INSERT INTO load_approvals(id,entity_id,grant_id,load_id,pocket_id,service_id,target_node_id,placement_revision,action,status,requested_by_node_id,approved_by_node_id,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET status=excluded.status,approved_by_node_id=excluded.approved_by_node_id,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.GrantID, value.LoadID, value.PocketID, value.ServiceID, value.TargetNodeID, value.PlacementRevision, value.Action, value.Status, value.RequestedByNodeID, value.ApprovedByNodeID, timeText(value.CreatedAt), timeText(value.UpdatedAt))
	return err
}

func scanLoadGrant(row interface{ Scan(...any) error }) (packagekernel.LoadGrant, error) {
	var value packagekernel.LoadGrant
	var actions, created, updated string
	var revoked sql.NullString
	var enabled int
	err := row.Scan(&value.ID, &value.EntityID, &value.Name, &value.ServiceID, &value.LoadID, &value.PocketID, &value.TargetNodeID, &actions, &value.Approval, &enabled, &revoked, &created, &updated)
	if err != nil {
		return value, err
	}
	_ = json.Unmarshal([]byte(actions), &value.Actions)
	value.Enabled = enabled != 0
	value.RevokedAt = parseNullableTime(revoked)
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, nil
}

func scanLoadApproval(row interface{ Scan(...any) error }) (packagekernel.LoadApproval, error) {
	var value packagekernel.LoadApproval
	var created, updated string
	err := row.Scan(&value.ID, &value.EntityID, &value.GrantID, &value.LoadID, &value.PocketID, &value.ServiceID, &value.TargetNodeID, &value.PlacementRevision, &value.Action, &value.Status, &value.RequestedByNodeID, &value.ApprovedByNodeID, &created, &updated)
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	return value, err
}
