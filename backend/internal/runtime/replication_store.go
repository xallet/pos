package runtime

import (
	"database/sql"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

// sqliteReplicationStore is the runtime adapter for the kernel's replication
// persistence contract. It stores only transport records and cursor metadata;
// resource payload materialization remains in replication.go.
type sqliteReplicationStore struct {
	db *sql.DB
}

var _ packagekernel.ReplicationStore = (*sqliteReplicationStore)(nil)

func (s *sqliteReplicationStore) AppendReplicationEvent(event packagekernel.ReplicationEvent) (bool, error) {
	result, err := s.db.Exec(`INSERT OR IGNORE INTO replication_events(id,origin_node_id,entity_id,kind,resource_id,body,occurred_at) VALUES(?,?,?,?,?,?,?)`, event.ID, event.OriginNodeID, event.EntityID, event.Kind, event.ResourceID, event.Body, timeText(event.OccurredAt))
	if err != nil {
		return false, err
	}
	affected, err := result.RowsAffected()
	return affected > 0, err
}

func (s *sqliteReplicationStore) ListReplicationEvents(after int64, limit int) ([]packagekernel.ReplicationEvent, int64, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(`SELECT seq,id,origin_node_id,entity_id,kind,resource_id,body,occurred_at FROM replication_events WHERE seq>? ORDER BY seq LIMIT ?`, after, limit)
	if err != nil {
		return nil, after, err
	}
	defer rows.Close()
	events := []packagekernel.ReplicationEvent{}
	next := after
	for rows.Next() {
		var event packagekernel.ReplicationEvent
		var occurred string
		if err := rows.Scan(&event.Cursor, &event.ID, &event.OriginNodeID, &event.EntityID, &event.Kind, &event.ResourceID, &event.Body, &occurred); err != nil {
			return nil, next, err
		}
		event.OccurredAt = parseTime(occurred)
		next = event.Cursor
		events = append(events, event)
	}
	return events, next, rows.Err()
}

func (s *sqliteReplicationStore) ListReplicationPeers() ([]packagekernel.ReplicationPeerState, error) {
	rows, err := s.db.Query(`SELECT node_id,pull_cursor,push_cursor,last_error,last_sync_at FROM replication_peers ORDER BY node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	peers := []packagekernel.ReplicationPeerState{}
	for rows.Next() {
		var peer packagekernel.ReplicationPeerState
		var lastSync sql.NullString
		if err := rows.Scan(&peer.NodeID, &peer.PullCursor, &peer.PushCursor, &peer.LastError, &lastSync); err != nil {
			return nil, err
		}
		peer.LastSyncAt = parseNullableTime(lastSync)
		peers = append(peers, peer)
	}
	return peers, rows.Err()
}

func (s *sqliteReplicationStore) NextReplicationCursor() (int64, error) {
	var cursor int64
	err := s.db.QueryRow(`SELECT COALESCE(MAX(seq),0) FROM replication_events`).Scan(&cursor)
	return cursor, err
}

func (s *sqliteReplicationStore) GetResourceVersion(kind, resourceID string) (*packagekernel.ReplicationVersion, error) {
	var occurred, origin string
	err := s.db.QueryRow(`SELECT occurred_at,origin_node_id FROM resource_versions WHERE kind=? AND resource_id=?`, kind, resourceID).Scan(&occurred, &origin)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &packagekernel.ReplicationVersion{OccurredAt: parseTime(occurred), OriginNodeID: origin}, nil
}

func (s *sqliteReplicationStore) PutResourceVersion(kind, resourceID string, version packagekernel.ReplicationVersion) error {
	_, err := s.db.Exec(`INSERT INTO resource_versions(kind,resource_id,occurred_at,origin_node_id) VALUES(?,?,?,?) ON CONFLICT(kind,resource_id) DO UPDATE SET occurred_at=excluded.occurred_at,origin_node_id=excluded.origin_node_id`, kind, resourceID, timeText(version.OccurredAt), version.OriginNodeID)
	return err
}

func (s *sqliteReplicationStore) EnsureReplicationPeer(nodeID string) (packagekernel.ReplicationPeerState, error) {
	var peer packagekernel.ReplicationPeerState
	var lastSync sql.NullString
	err := s.db.QueryRow(`SELECT node_id,pull_cursor,push_cursor,last_error,last_sync_at FROM replication_peers WHERE node_id=?`, nodeID).Scan(&peer.NodeID, &peer.PullCursor, &peer.PushCursor, &peer.LastError, &lastSync)
	if err == sql.ErrNoRows {
		if _, err := s.db.Exec(`INSERT INTO replication_peers(node_id) VALUES(?)`, nodeID); err != nil {
			return peer, err
		}
		peer.NodeID = nodeID
		return peer, nil
	}
	if err != nil {
		return peer, err
	}
	peer.LastSyncAt = parseNullableTime(lastSync)
	return peer, nil
}

func (s *sqliteReplicationStore) SaveReplicationPeer(peer packagekernel.ReplicationPeerState) error {
	var lastSync any
	if peer.LastSyncAt != nil {
		lastSync = timeText(*peer.LastSyncAt)
	}
	_, err := s.db.Exec(`INSERT INTO replication_peers(node_id,pull_cursor,push_cursor,last_error,last_sync_at) VALUES(?,?,?,?,?) ON CONFLICT(node_id) DO UPDATE SET pull_cursor=excluded.pull_cursor,push_cursor=excluded.push_cursor,last_error=excluded.last_error,last_sync_at=excluded.last_sync_at`, peer.NodeID, peer.PullCursor, peer.PushCursor, peer.LastError, lastSync)
	return err
}

func (s *sqliteReplicationStore) UpdateReplicationPeerError(nodeID, message string, lastSyncAt *time.Time) error {
	var lastSync any
	if lastSyncAt != nil {
		lastSync = timeText(*lastSyncAt)
	}
	_, err := s.db.Exec(`INSERT INTO replication_peers(node_id,last_error,last_sync_at) VALUES(?,?,?) ON CONFLICT(node_id) DO UPDATE SET last_error=excluded.last_error,last_sync_at=COALESCE(excluded.last_sync_at,replication_peers.last_sync_at)`, nodeID, message, lastSync)
	return err
}
