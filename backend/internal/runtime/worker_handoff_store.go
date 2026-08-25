package runtime

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

type sqliteWorkerHandoffStore struct {
	db *sql.DB
}

var _ packagekernel.WorkerHandoffStore = (*sqliteWorkerHandoffStore)(nil)

func (c *ControlPlane) workerHandoffRepository() packagekernel.WorkerHandoffStore {
	if c.workerHandoffStore != nil {
		return c.workerHandoffStore
	}
	return &sqliteWorkerHandoffStore{db: c.db}
}

func (s *sqliteWorkerHandoffStore) GetWorkerHandoff(id string) (packageprotocol.WorkerHandoffRecord, error) {
	return scanWorkerHandoffRecord(s.db.QueryRow(workerHandoffSelect+` WHERE id=?`, strings.TrimSpace(id)))
}

func (s *sqliteWorkerHandoffStore) GetWorkerHandoffByIdempotency(key string) (packageprotocol.WorkerHandoffRecord, error) {
	return scanWorkerHandoffRecord(s.db.QueryRow(workerHandoffSelect+` WHERE idempotency_key=?`, strings.TrimSpace(key)))
}

func (s *sqliteWorkerHandoffStore) ListWorkerHandoffs(limit int) ([]packageprotocol.WorkerHandoffRecord, error) {
	rows, err := s.db.Query(workerHandoffSelect+` ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packageprotocol.WorkerHandoffRecord{}
	for rows.Next() {
		value, err := scanWorkerHandoffRecord(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteWorkerHandoffStore) PutWorkerHandoff(value packageprotocol.WorkerHandoffRecord) error {
	_, err := s.db.Exec(
		`INSERT INTO worker_handoffs(id,request_id,idempotency_key,worker_id,package_id,source_node_id,target_node_id,pocket_id,item_id,approval_id,mode,stage,target_load_id,reason,retryable,checkpoint,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.RequestID, value.IdempotencyKey, value.WorkerID, value.PackageID,
		value.SourceNodeID, value.TargetNodeID, value.PocketID, value.ItemID, value.ApprovalID,
		value.Mode, value.Stage, value.TargetLoadID,
		value.Reason, boolInt(value.Retryable), workerCheckpointText(value.Checkpoint), timeText(value.CreatedAt), timeText(value.UpdatedAt),
	)
	return err
}

func (s *sqliteWorkerHandoffStore) UpdateWorkerHandoffStage(id string, stage packageprotocol.WorkerHandoffStage, reason string, retryable bool, updatedAt time.Time) error {
	_, err := s.db.Exec(
		`UPDATE worker_handoffs SET stage=?,reason=?,retryable=?,updated_at=? WHERE id=?`,
		stage, strings.TrimSpace(reason), boolInt(retryable), timeText(updatedAt), id,
	)
	return err
}

func (s *sqliteWorkerHandoffStore) SetWorkerHandoffTargetLoad(id, targetLoadID string, updatedAt time.Time) error {
	_, err := s.db.Exec(
		`UPDATE worker_handoffs SET target_load_id=?,updated_at=? WHERE id=?`,
		targetLoadID, timeText(updatedAt), id,
	)
	return err
}

const workerHandoffSelect = `SELECT id,request_id,idempotency_key,worker_id,package_id,source_node_id,target_node_id,pocket_id,item_id,approval_id,mode,stage,target_load_id,reason,retryable,checkpoint,created_at,updated_at FROM worker_handoffs`

func scanWorkerHandoffRecord(row rowScanner) (packageprotocol.WorkerHandoffRecord, error) {
	var value packageprotocol.WorkerHandoffRecord
	var retryable int
	var checkpointJSON, created, updated string
	err := row.Scan(
		&value.ID, &value.RequestID, &value.IdempotencyKey, &value.WorkerID, &value.PackageID,
		&value.SourceNodeID, &value.TargetNodeID, &value.PocketID, &value.ItemID, &value.ApprovalID,
		&value.Mode, &value.Stage, &value.TargetLoadID,
		&value.Reason, &retryable, &checkpointJSON, &created, &updated,
	)
	if err != nil {
		return value, err
	}
	value.Retryable = retryable != 0
	if strings.TrimSpace(checkpointJSON) != "" {
		var checkpoint packageprotocol.WorkerCheckpoint
		if err := json.Unmarshal([]byte(checkpointJSON), &checkpoint); err != nil {
			return value, err
		}
		value.Checkpoint = &checkpoint
	}
	value.CreatedAt, value.UpdatedAt = parseTime(created), parseTime(updated)
	value.Protocol = packageprotocol.WorkerHandoffProtocolVersion
	return value, nil
}

func workerCheckpointText(value *packageprotocol.WorkerCheckpoint) string {
	if value == nil {
		return ""
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(payload)
}
