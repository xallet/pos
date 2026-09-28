package kernel

import "time"

// ReplicationStore is the persistence boundary for append-only Node sync.
// Domain materialization remains with the runtime adapter; this contract only
// covers transport records, conflict versions, and peer cursors.
type ReplicationStore interface {
	AppendReplicationEvent(ReplicationEvent) (bool, error)
	ListReplicationEvents(after int64, limit int) ([]ReplicationEvent, int64, error)
	ListReplicationPeers() ([]ReplicationPeerState, error)
	NextReplicationCursor() (int64, error)

	GetResourceVersion(kind, resourceID string) (*ReplicationVersion, error)
	PutResourceVersion(kind, resourceID string, version ReplicationVersion) error

	EnsureReplicationPeer(nodeID string) (ReplicationPeerState, error)
	SaveReplicationPeer(state ReplicationPeerState) error
	UpdateReplicationPeerError(nodeID, message string, lastSyncAt *time.Time) error
}
