package runtime

import (
	"context"
	"database/sql"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteDeliveryStore is the runtime persistence adapter for durable delivery
// records. It owns atomic queue claiming but not the delivery state machine's
// policy or the network side effects.
type sqliteDeliveryStore struct {
	db *sql.DB
}

var _ packagekernel.DeliveryStore = (*sqliteDeliveryStore)(nil)

func (c *ControlPlane) deliveryRepository() packagekernel.DeliveryStore {
	if c.deliveryStore != nil {
		return c.deliveryStore
	}
	return &sqliteDeliveryStore{db: c.db}
}

func (s *sqliteDeliveryStore) ListDeliveries() ([]packagekernel.Delivery, error) {
	rows, err := s.db.Query(deliverySelect + ` ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.Delivery{}
	for rows.Next() {
		value, err := scanDelivery(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteDeliveryStore) GetDelivery(id string) (packagekernel.Delivery, error) {
	return scanDelivery(s.db.QueryRow(deliverySelect+` WHERE id=?`, id))
}

func (s *sqliteDeliveryStore) CreateDelivery(value packagekernel.Delivery) (bool, error) {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO deliveries(id,entity_id,event_id,content_id,route_id,grant_id,target_capability,selected_node_id,endpoint_id,status,envelope,idempotency_key,attempt_count,next_attempt_at,last_status_code,last_error,approved_at,rejected_at,delivered_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, value.ID, value.EntityID, value.EventID, value.ContentID, value.RouteID, value.GrantID, value.TargetCapability, value.SelectedNodeID, value.EndpointID, value.Status, value.Envelope, value.IdempotencyKey, value.AttemptCount, nullableTimeText(value.NextAttemptAt), value.LastStatusCode, value.LastError, nullableTimeText(value.ApprovedAt), nullableTimeText(value.RejectedAt), nullableTimeText(value.DeliveredAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (s *sqliteDeliveryStore) UpsertDelivery(value packagekernel.Delivery) error {
	_, err := s.db.Exec(`INSERT INTO deliveries(id,entity_id,event_id,content_id,route_id,grant_id,target_capability,selected_node_id,endpoint_id,status,envelope,idempotency_key,attempt_count,next_attempt_at,last_status_code,last_error,approved_at,rejected_at,delivered_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET selected_node_id=excluded.selected_node_id,endpoint_id=excluded.endpoint_id,status=excluded.status,attempt_count=excluded.attempt_count,next_attempt_at=excluded.next_attempt_at,last_status_code=excluded.last_status_code,last_error=excluded.last_error,approved_at=excluded.approved_at,rejected_at=excluded.rejected_at,delivered_at=excluded.delivered_at,updated_at=excluded.updated_at`, value.ID, value.EntityID, value.EventID, value.ContentID, value.RouteID, value.GrantID, value.TargetCapability, value.SelectedNodeID, value.EndpointID, value.Status, value.Envelope, value.IdempotencyKey, value.AttemptCount, nullableTimeText(value.NextAttemptAt), value.LastStatusCode, value.LastError, nullableTimeText(value.ApprovedAt), nullableTimeText(value.RejectedAt), nullableTimeText(value.DeliveredAt), timeText(value.CreatedAt), timeText(value.UpdatedAt))
	return err
}

func (s *sqliteDeliveryStore) ClaimNextDelivery(now time.Time) (packagekernel.Delivery, bool, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return packagekernel.Delivery{}, false, err
	}
	defer tx.Rollback()
	row := tx.QueryRow(deliverySelect+` WHERE status=? OR (status=? AND (next_attempt_at IS NULL OR next_attempt_at<=?)) ORDER BY created_at LIMIT 1`, DeliveryQueued, DeliveryRetryWait, timeText(now))
	delivery, err := scanDelivery(row)
	if err == sql.ErrNoRows {
		return packagekernel.Delivery{}, false, nil
	}
	if err != nil {
		return packagekernel.Delivery{}, false, err
	}
	result, err := tx.Exec(`UPDATE deliveries SET status=?,updated_at=? WHERE id=? AND status IN (?,?)`, DeliveryDelivering, timeText(now), delivery.ID, DeliveryQueued, DeliveryRetryWait)
	if err != nil {
		return packagekernel.Delivery{}, false, err
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return packagekernel.Delivery{}, false, nil
	}
	if err := tx.Commit(); err != nil {
		return packagekernel.Delivery{}, false, err
	}
	delivery.Status = DeliveryDelivering
	delivery.UpdatedAt = now
	return delivery, true, nil
}
