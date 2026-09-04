package runtime

import (
	"database/sql"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteOperationStore is the runtime persistence adapter for normalized
// control-plane operations. It does not decide which state transitions are
// valid or when an operation is complete.
type sqliteOperationStore struct {
	db *sql.DB
}

var _ packagekernel.OperationStore = (*sqliteOperationStore)(nil)

func (c *ControlPlane) operationRepository() packagekernel.OperationStore {
	if c.operationStore != nil {
		return c.operationStore
	}
	return &sqliteOperationStore{db: c.db}
}

func (s *sqliteOperationStore) CreateOperation(value packagekernel.Operation) error {
	_, err := s.db.Exec(`INSERT INTO operations(id,entity_id,kind,subject,status,message,result,created_at,updated_at,completed_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, value.ID, value.EntityID, value.Kind, value.Subject, value.Status, value.Message, jsonText(value.Result), timeText(value.CreatedAt), timeText(value.UpdatedAt), nullableTimeText(value.CompletedAt))
	return err
}

func (s *sqliteOperationStore) UpdateOperation(value packagekernel.Operation) (bool, error) {
	result, err := s.db.Exec(`UPDATE operations SET status=?,message=?,result=?,updated_at=?,completed_at=? WHERE id=?`, value.Status, value.Message, jsonText(value.Result), timeText(value.UpdatedAt), nullableTimeText(value.CompletedAt), value.ID)
	if err != nil {
		return false, err
	}
	changed, err := result.RowsAffected()
	return changed == 1, err
}

func (s *sqliteOperationStore) GetOperation(id string) (packagekernel.Operation, error) {
	return scanOperation(s.db.QueryRow(`SELECT id,entity_id,kind,subject,status,message,result,created_at,updated_at,completed_at FROM operations WHERE id=?`, id))
}

func (s *sqliteOperationStore) ListOperations(entityID string, limit int) ([]packagekernel.Operation, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT id,entity_id,kind,subject,status,message,result,created_at,updated_at,completed_at FROM operations WHERE entity_id=? ORDER BY created_at DESC LIMIT ?`, entityID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.Operation{}
	for rows.Next() {
		value, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteOperationStore) ListInFlightOperations() ([]packagekernel.Operation, error) {
	rows, err := s.db.Query(`SELECT id,entity_id,kind,subject,status,message,result,created_at,updated_at,completed_at FROM operations WHERE status IN (?,?) ORDER BY created_at,id`, packagekernel.OperationAccepted, packagekernel.OperationRunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.Operation{}
	for rows.Next() {
		value, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}
