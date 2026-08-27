package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteLinkBindingStore struct {
	db *sql.DB
}

var _ packagekernel.LinkBindingStore = (*sqliteLinkBindingStore)(nil)

func (c *ControlPlane) linkBindingRepository() packagekernel.LinkBindingStore {
	if c.linkBindingStore != nil {
		return c.linkBindingStore
	}
	return &sqliteLinkBindingStore{db: c.db}
}

func (s *sqliteLinkBindingStore) GetLinkBinding(pocketID, itemID string) (packagekernel.LinkBindingRecord, bool, error) {
	var value packagekernel.LinkBindingRecord
	var capabilities, created, updated string
	var approved, rejected, released sql.NullString
	err := s.db.QueryRow(`SELECT computer_node_id,package_id,context_id,link_node_id,capabilities,status,created_at,updated_at,approved_at,rejected_at,released_at FROM link_bindings WHERE pocket_id=? AND item_id=?`, pocketID, itemID).Scan(&value.ComputerNodeID, &value.PackageID, &value.ContextID, &value.LinkNodeID, &capabilities, &value.Status, &created, &updated, &approved, &rejected, &released)
	if errors.Is(err, sql.ErrNoRows) {
		return packagekernel.LinkBindingRecord{}, false, nil
	}
	if err != nil {
		return packagekernel.LinkBindingRecord{}, false, err
	}
	value.PocketID, value.ItemID = pocketID, itemID
	if err := json.Unmarshal([]byte(capabilities), &value.Capabilities); err != nil {
		return packagekernel.LinkBindingRecord{}, false, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	value.ApprovedAt = nullableTime(approved)
	value.RejectedAt = nullableTime(rejected)
	value.ReleasedAt = nullableTime(released)
	return value, true, nil
}

func (s *sqliteLinkBindingStore) PutLinkBinding(value packagekernel.LinkBindingRecord) error {
	capabilities, err := json.Marshal(value.Capabilities)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO link_bindings(pocket_id,item_id,computer_node_id,package_id,context_id,link_node_id,capabilities,status,created_at,updated_at,approved_at,rejected_at,released_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(pocket_id,item_id) DO UPDATE SET computer_node_id=excluded.computer_node_id,package_id=excluded.package_id,context_id=excluded.context_id,link_node_id=excluded.link_node_id,capabilities=excluded.capabilities,status=excluded.status,updated_at=excluded.updated_at,approved_at=excluded.approved_at,rejected_at=excluded.rejected_at,released_at=excluded.released_at`, value.PocketID, value.ItemID, value.ComputerNodeID, value.PackageID, value.ContextID, value.LinkNodeID, string(capabilities), value.Status, timeText(value.CreatedAt), timeText(value.UpdatedAt), nullableTimeText(value.ApprovedAt), nullableTimeText(value.RejectedAt), nullableTimeText(value.ReleasedAt))
	return err
}

type sqliteLinkCommandStore struct {
	db *sql.DB
}

var _ packagekernel.LinkCommandStore = (*sqliteLinkCommandStore)(nil)

func (c *ControlPlane) linkCommandRepository() packagekernel.LinkCommandStore {
	if c.linkCommandStore != nil {
		return c.linkCommandStore
	}
	return &sqliteLinkCommandStore{db: c.db}
}

func (s *sqliteLinkCommandStore) PutLinkCommand(value packagekernel.LinkCommandRecord) error {
	_, err := s.db.Exec(`INSERT INTO link_commands(id,pocket_id,item_id,load_id,context_id,link_node_id,capability,payload,status,expires_at,created_at,updated_at,completed_at,result) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, value.ID, value.PocketID, value.ItemID, value.LoadID, value.ContextID, value.LinkNodeID, value.Capability, string(value.Payload), value.Status, timeText(value.ExpiresAt), timeText(value.CreatedAt), timeText(value.UpdatedAt), nullableTimeText(value.CompletedAt), value.Result)
	return err
}

func (s *sqliteLinkCommandStore) ExpireLinkCommands(now time.Time) error {
	_, err := s.db.Exec(`UPDATE link_commands SET status='expired',updated_at=? WHERE status IN ('queued','delivered') AND expires_at<?`, timeText(now), timeText(now))
	return err
}

func (s *sqliteLinkCommandStore) ClaimLinkCommands(linkNodeID, contextID string, now time.Time) ([]packagekernel.LinkCommandRecord, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id,pocket_id,item_id,load_id,context_id,link_node_id,capability,payload,status,expires_at,result,created_at,updated_at,completed_at FROM link_commands WHERE link_node_id=? AND context_id=? AND status='queued' AND expires_at>=? ORDER BY created_at`, linkNodeID, contextID, timeText(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.LinkCommandRecord{}
	for rows.Next() {
		value, err := scanLinkCommand(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for index := range values {
		if _, err := tx.Exec(`UPDATE link_commands SET status='delivered',updated_at=? WHERE id=? AND status='queued'`, timeText(now), values[index].ID); err != nil {
			return nil, err
		}
		values[index].Status = "delivered"
		values[index].UpdatedAt = now
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return values, nil
}

func (s *sqliteLinkCommandStore) GetLinkCommand(id string) (packagekernel.LinkCommandRecord, error) {
	return scanLinkCommand(s.db.QueryRow(`SELECT id,pocket_id,item_id,load_id,context_id,link_node_id,capability,payload,status,expires_at,result,created_at,updated_at,completed_at FROM link_commands WHERE id=?`, id))
}

func (s *sqliteLinkCommandStore) UpdateLinkCommand(value packagekernel.LinkCommandRecord) error {
	_, err := s.db.Exec(`UPDATE link_commands SET status=?,result=?,completed_at=?,updated_at=? WHERE id=?`, value.Status, value.Result, nullableTimeText(value.CompletedAt), timeText(value.UpdatedAt), value.ID)
	return err
}

type linkCommandScanner interface {
	Scan(dest ...any) error
}

func scanLinkCommand(scanner linkCommandScanner) (packagekernel.LinkCommandRecord, error) {
	var value packagekernel.LinkCommandRecord
	var payload, expires, created, updated string
	var completed sql.NullString
	if err := scanner.Scan(&value.ID, &value.PocketID, &value.ItemID, &value.LoadID, &value.ContextID, &value.LinkNodeID, &value.Capability, &payload, &value.Status, &expires, &value.Result, &created, &updated, &completed); err != nil {
		return packagekernel.LinkCommandRecord{}, err
	}
	value.Payload = json.RawMessage(payload)
	value.ExpiresAt = parseTime(expires)
	value.CreatedAt = parseTime(created)
	value.UpdatedAt = parseTime(updated)
	if completed.Valid && completed.String != "" {
		completedAt := parseTime(completed.String)
		value.CompletedAt = &completedAt
	}
	return value, nil
}

func nullableTime(value sql.NullString) *time.Time {
	if !value.Valid || value.String == "" {
		return nil
	}
	parsed := parseTime(value.String)
	return &parsed
}
