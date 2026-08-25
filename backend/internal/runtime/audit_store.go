package runtime

import (
	"database/sql"
	"encoding/json"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteAuditStore is the runtime persistence adapter for neutral audit
// entries. It does not decide which runtime actions must be audited.
type sqliteAuditStore struct {
	db *sql.DB
}

var _ packagekernel.AuditStore = (*sqliteAuditStore)(nil)

func (c *ControlPlane) auditRepository() packagekernel.AuditStore {
	if c.auditStore != nil {
		return c.auditStore
	}
	return &sqliteAuditStore{db: c.db}
}

func (s *sqliteAuditStore) ListAuditEntries(entityID string, limit int) ([]packagekernel.AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	rows, err := s.db.Query(`SELECT id,entity_id,kind,resource_id,details,occurred_at FROM audit_entries WHERE entity_id=? ORDER BY occurred_at DESC LIMIT ?`, entityID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.AuditEntry{}
	for rows.Next() {
		var value packagekernel.AuditEntry
		var details, occurred string
		if err := rows.Scan(&value.ID, &value.EntityID, &value.Kind, &value.ResourceID, &details, &occurred); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(details), &value.Details)
		value.OccurredAt = parseTime(occurred)
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteAuditStore) AppendAuditEntry(value packagekernel.AuditEntry) error {
	_, err := s.db.Exec(`INSERT INTO audit_entries(id,entity_id,kind,resource_id,details,occurred_at) VALUES(?,?,?,?,?,?)`, value.ID, value.EntityID, value.Kind, value.ResourceID, jsonText(value.Details), timeText(value.OccurredAt))
	return err
}
