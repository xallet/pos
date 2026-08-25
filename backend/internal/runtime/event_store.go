package runtime

import (
	"database/sql"
	"encoding/json"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteEventStore is the runtime persistence adapter for normalized events.
// It stores normalized and privacy-filtered records but does not decide how
// events are routed or delivered.
type sqliteEventStore struct {
	db *sql.DB
}

var _ packagekernel.EventStore = (*sqliteEventStore)(nil)

func (c *ControlPlane) eventRepository() packagekernel.EventStore {
	if c.eventStore != nil {
		return c.eventStore
	}
	return &sqliteEventStore{db: c.db}
}

func (s *sqliteEventStore) AppendCanonicalEvent(value packagekernel.CanonicalEvent) (bool, error) {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO canonical_events(content_id,entity_id,account_link_id,identity_body,event_body,identity_strength,first_observed_at) VALUES(?,?,?,?,?,?,?)`, value.ContentID, value.EntityID, value.AccountLinkID, jsonText(value.Identity), jsonText(value.Event), value.IdentityStrength, timeText(value.FirstObservedAt))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (s *sqliteEventStore) AppendEventObservation(value packagekernel.EventObservation) (bool, error) {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO event_observations(id,event_id,content_id,binding_id,node_id,adapter_id,provider_event_id,payload_cid,body,observed_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, value.ID, value.ContentID, value.ContentID, value.BindingID, value.NodeID, value.AdapterID, value.ProviderEventID, value.PayloadCID, jsonText(value.Event), timeText(value.ObservedAt))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (s *sqliteEventStore) AppendChannelEvent(event packagekernel.ChannelEvent, accountLinkID string) (bool, error) {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO channel_events(id,account_link_id,provider_event_id,logical_key,body,received_at) VALUES(?,?,?,?,?,?)`, event.ContentID, accountLinkID, event.ProviderEventID, event.ContentID, jsonText(event), timeText(event.ReceivedAt))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (s *sqliteEventStore) ListCanonicalEvents(limit int) ([]packagekernel.CanonicalEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT content_id,entity_id,account_link_id,identity_body,event_body,identity_strength,first_observed_at FROM canonical_events ORDER BY first_observed_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.CanonicalEvent{}
	for rows.Next() {
		value, err := scanCanonicalEvent(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteEventStore) GetCanonicalEvent(contentID string) (packagekernel.CanonicalEvent, error) {
	return scanCanonicalEvent(s.db.QueryRow(`SELECT content_id,entity_id,account_link_id,identity_body,event_body,identity_strength,first_observed_at FROM canonical_events WHERE content_id=?`, contentID))
}

func (s *sqliteEventStore) ListEventObservations(contentID string) ([]packagekernel.EventObservation, error) {
	rows, err := s.db.Query(`SELECT id,content_id,binding_id,node_id,adapter_id,provider_event_id,payload_cid,body,observed_at FROM event_observations WHERE content_id=? ORDER BY observed_at`, contentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.EventObservation{}
	for rows.Next() {
		var value packagekernel.EventObservation
		var body, observed string
		if err := rows.Scan(&value.ID, &value.ContentID, &value.BindingID, &value.NodeID, &value.AdapterID, &value.ProviderEventID, &value.PayloadCID, &body, &observed); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &value.Event); err != nil {
			return nil, err
		}
		value.ObservedAt = parseTime(observed)
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteEventStore) PutQuarantinedEvent(value packagekernel.QuarantinedEvent) (bool, error) {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO quarantined_events(event_id,body,reason,created_at,resolved_at) VALUES(?,?,?,?,?)`, value.Event.ID, jsonText(value.Event), value.Reason, timeText(value.CreatedAt), nullableTimeText(value.ResolvedAt))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected == 1, err
}

func (s *sqliteEventStore) ListQuarantinedEvents() ([]packagekernel.QuarantinedEvent, error) {
	rows, err := s.db.Query(`SELECT body,reason,created_at,resolved_at FROM quarantined_events ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []packagekernel.QuarantinedEvent{}
	for rows.Next() {
		var value packagekernel.QuarantinedEvent
		var body, created string
		var resolved sql.NullString
		if err := rows.Scan(&body, &value.Reason, &created, &resolved); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &value.Event); err != nil {
			return nil, err
		}
		value.CreatedAt, value.ResolvedAt = parseTime(created), parseNullableTime(resolved)
		values = append(values, value)
	}
	return values, rows.Err()
}

func (s *sqliteEventStore) GetUnresolvedQuarantinedEvent(eventID string) (packagekernel.QuarantinedEvent, error) {
	var value packagekernel.QuarantinedEvent
	var body, created string
	err := s.db.QueryRow(`SELECT body,reason,created_at FROM quarantined_events WHERE event_id=? AND resolved_at IS NULL`, eventID).Scan(&body, &value.Reason, &created)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal([]byte(body), &value.Event); err != nil {
		return value, err
	}
	value.CreatedAt = parseTime(created)
	return value, nil
}

func (s *sqliteEventStore) ResolveQuarantinedEvent(eventID string, resolvedAt time.Time) error {
	_, err := s.db.Exec(`UPDATE quarantined_events SET resolved_at=? WHERE event_id=?`, timeText(resolvedAt), eventID)
	return err
}
