package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteBrowserBindingStore struct {
	db *sql.DB
}

var _ packagekernel.BrowserBindingStore = (*sqliteBrowserBindingStore)(nil)

func (c *ControlPlane) browserBindingRepository() packagekernel.BrowserBindingStore {
	if c.browserBindingStore != nil {
		return c.browserBindingStore
	}
	return &sqliteBrowserBindingStore{db: c.db}
}

func (s *sqliteBrowserBindingStore) GetBrowserBinding(pocketID, itemID string) (packagekernel.BrowserBindingRecord, bool, error) {
	var value packagekernel.BrowserBindingRecord
	var capabilities, created, updated string
	var approved, rejected, released sql.NullString
	err := s.db.QueryRow(`SELECT computer_node_id,manager_id,context_id,link_node_id,capabilities,status,created_at,updated_at,approved_at,rejected_at,released_at FROM browser_bindings WHERE pocket_id=? AND item_id=?`, pocketID, itemID).Scan(&value.ComputerNodeID, &value.ManagerPackageID, &value.ContextID, &value.LinkNodeID, &capabilities, &value.Status, &created, &updated, &approved, &rejected, &released)
	if errors.Is(err, sql.ErrNoRows) {
		return packagekernel.BrowserBindingRecord{}, false, nil
	}
	if err != nil {
		return packagekernel.BrowserBindingRecord{}, false, err
	}
	value.PocketID, value.ItemID = pocketID, itemID
	if err := json.Unmarshal([]byte(capabilities), &value.Capabilities); err != nil {
		return packagekernel.BrowserBindingRecord{}, false, err
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	value.ApprovedAt = nullableTime(approved)
	value.RejectedAt = nullableTime(rejected)
	value.ReleasedAt = nullableTime(released)
	return value, true, nil
}

func (s *sqliteBrowserBindingStore) PutBrowserBinding(value packagekernel.BrowserBindingRecord) error {
	capabilities, err := json.Marshal(value.Capabilities)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO browser_bindings(pocket_id,item_id,computer_node_id,manager_id,context_id,link_node_id,capabilities,status,created_at,updated_at,approved_at,rejected_at,released_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(pocket_id,item_id) DO UPDATE SET computer_node_id=excluded.computer_node_id,manager_id=excluded.manager_id,context_id=excluded.context_id,link_node_id=excluded.link_node_id,capabilities=excluded.capabilities,status=excluded.status,updated_at=excluded.updated_at,approved_at=excluded.approved_at,rejected_at=excluded.rejected_at,released_at=excluded.released_at`, value.PocketID, value.ItemID, value.ComputerNodeID, value.ManagerPackageID, value.ContextID, value.LinkNodeID, string(capabilities), value.Status, timeText(value.CreatedAt), timeText(value.UpdatedAt), nullableTimeText(value.ApprovedAt), nullableTimeText(value.RejectedAt), nullableTimeText(value.ReleasedAt))
	return err
}

type sqliteBrowserInboxStore struct {
	db *sql.DB
}

var _ packagekernel.BrowserInboxStore = (*sqliteBrowserInboxStore)(nil)

func (c *ControlPlane) browserInboxRepository() packagekernel.BrowserInboxStore {
	if c.browserInboxStore != nil {
		return c.browserInboxStore
	}
	return &sqliteBrowserInboxStore{db: c.db}
}

func (s *sqliteBrowserInboxStore) PutBrowserInboxCommand(value packagekernel.BrowserInboxCommandRecord) error {
	_, err := s.db.Exec(`INSERT INTO browser_inbox_commands(id,pocket_id,item_id,load_id,context_id,link_node_id,capability,payload,status,expires_at,created_at,updated_at,completed_at,result) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, value.ID, value.PocketID, value.ItemID, value.LoadID, value.ContextID, value.LinkNodeID, value.Capability, string(value.Payload), value.Status, timeText(value.ExpiresAt), timeText(value.CreatedAt), timeText(value.UpdatedAt), nullableTimeText(value.CompletedAt), value.Result)
	return err
}

func (s *sqliteBrowserInboxStore) ExpireBrowserInboxCommands(now time.Time) error {
	_, err := s.db.Exec(`UPDATE browser_inbox_commands SET status='expired',updated_at=? WHERE status IN ('queued','delivered') AND expires_at<?`, timeText(now), timeText(now))
	return err
}

func (s *sqliteBrowserInboxStore) ClaimBrowserInboxCommands(linkNodeID, contextID string, now time.Time) ([]packagekernel.BrowserInboxCommandRecord, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id,pocket_id,item_id,load_id,context_id,link_node_id,capability,payload,status,expires_at,result,created_at,updated_at,completed_at FROM browser_inbox_commands WHERE link_node_id=? AND context_id=? AND status='queued' AND expires_at>=? ORDER BY created_at`, linkNodeID, contextID, timeText(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.BrowserInboxCommandRecord{}
	for rows.Next() {
		value, err := scanBrowserInboxCommand(rows)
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
		if _, err := tx.Exec(`UPDATE browser_inbox_commands SET status='delivered',updated_at=? WHERE id=? AND status='queued'`, timeText(now), values[index].ID); err != nil {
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

func (s *sqliteBrowserInboxStore) GetBrowserInboxCommand(id string) (packagekernel.BrowserInboxCommandRecord, error) {
	return scanBrowserInboxCommand(s.db.QueryRow(`SELECT id,pocket_id,item_id,load_id,context_id,link_node_id,capability,payload,status,expires_at,result,created_at,updated_at,completed_at FROM browser_inbox_commands WHERE id=?`, id))
}

func (s *sqliteBrowserInboxStore) UpdateBrowserInboxCommand(value packagekernel.BrowserInboxCommandRecord) error {
	_, err := s.db.Exec(`UPDATE browser_inbox_commands SET status=?,result=?,completed_at=?,updated_at=? WHERE id=?`, value.Status, value.Result, nullableTimeText(value.CompletedAt), timeText(value.UpdatedAt), value.ID)
	return err
}

type browserInboxScanner interface {
	Scan(dest ...any) error
}

func scanBrowserInboxCommand(scanner browserInboxScanner) (packagekernel.BrowserInboxCommandRecord, error) {
	var value packagekernel.BrowserInboxCommandRecord
	var payload, expires, created, updated string
	var completed sql.NullString
	if err := scanner.Scan(&value.ID, &value.PocketID, &value.ItemID, &value.LoadID, &value.ContextID, &value.LinkNodeID, &value.Capability, &payload, &value.Status, &expires, &value.Result, &created, &updated, &completed); err != nil {
		return packagekernel.BrowserInboxCommandRecord{}, err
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
