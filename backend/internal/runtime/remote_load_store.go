package runtime

import (
	"database/sql"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

type sqliteRemoteLoadCommandStore struct {
	db *sql.DB
}

var _ packagekernel.RemoteLoadCommandStore = (*sqliteRemoteLoadCommandStore)(nil)

func (c *ControlPlane) remoteLoadCommandRepository() packagekernel.RemoteLoadCommandStore {
	if c.remoteLoadCommandStore != nil {
		return c.remoteLoadCommandStore
	}
	return &sqliteRemoteLoadCommandStore{db: c.db}
}

func (c *ControlPlane) remoteLoadNonceRepository() packagekernel.RemoteLoadNonceStore {
	return c.remoteLoadLogNonceRepository()
}

func (s *sqliteRemoteLoadCommandStore) GetRemoteLoadCommand(idempotencyKey string) (packagekernel.RemoteLoadCommandRecord, error) {
	var value packagekernel.RemoteLoadCommandRecord
	var accepted string
	err := s.db.QueryRow(
		`SELECT id,source_node_id,target_node_id,load_id,pocket_id,guest_computer_id,service_id,package_id,engine_id,placement_revision,desired_status,approval_id,idempotency_key,status,accepted_at FROM remote_load_commands WHERE idempotency_key=?`,
		idempotencyKey,
	).Scan(
		&value.ID,
		&value.SourceNodeID,
		&value.TargetNodeID,
		&value.LoadID,
		&value.PocketID,
		&value.GuestComputerID,
		&value.ServiceID,
		&value.PackageID,
		&value.EngineID,
		&value.PlacementRevision,
		&value.DesiredStatus,
		&value.ApprovalID,
		&value.IdempotencyKey,
		&value.Status,
		&accepted,
	)
	if err != nil {
		return value, err
	}
	value.AcceptedAt = parseTime(accepted)
	return value, nil
}

func (s *sqliteRemoteLoadCommandStore) PutRemoteLoadCommand(value packagekernel.RemoteLoadCommandRecord) error {
	_, err := s.db.Exec(
		`INSERT INTO remote_load_commands(id,source_node_id,target_node_id,load_id,pocket_id,guest_computer_id,service_id,package_id,engine_id,placement_revision,desired_status,approval_id,idempotency_key,status,accepted_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID,
		value.SourceNodeID,
		value.TargetNodeID,
		value.LoadID,
		value.PocketID,
		value.GuestComputerID,
		value.ServiceID,
		value.PackageID,
		value.EngineID,
		value.PlacementRevision,
		value.DesiredStatus,
		value.ApprovalID,
		value.IdempotencyKey,
		value.Status,
		timeText(value.AcceptedAt),
	)
	return err
}

func (s *sqliteRemoteLoadCommandStore) UpdateRemoteLoadCommandStatus(id, status string) error {
	_, err := s.db.Exec(`UPDATE remote_load_commands SET status=? WHERE id=?`, status, id)
	return err
}
