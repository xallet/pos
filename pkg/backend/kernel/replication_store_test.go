package kernel

import (
	"testing"
	"time"
)

type replicationStoreProbe struct{}

func (replicationStoreProbe) AppendReplicationEvent(ReplicationEvent) (bool, error) {
	return false, nil
}
func (replicationStoreProbe) ListReplicationEvents(int64, int) ([]ReplicationEvent, int64, error) {
	return nil, 0, nil
}
func (replicationStoreProbe) ListReplicationPeers() ([]ReplicationPeerState, error) {
	return nil, nil
}
func (replicationStoreProbe) NextReplicationCursor() (int64, error) { return 0, nil }
func (replicationStoreProbe) GetResourceVersion(string, string) (*ReplicationVersion, error) {
	return nil, nil
}
func (replicationStoreProbe) PutResourceVersion(string, string, ReplicationVersion) error { return nil }
func (replicationStoreProbe) EnsureReplicationPeer(string) (ReplicationPeerState, error) {
	return ReplicationPeerState{}, nil
}
func (replicationStoreProbe) SaveReplicationPeer(ReplicationPeerState) error { return nil }
func (replicationStoreProbe) UpdateReplicationPeerError(string, string, *time.Time) error {
	return nil
}

func TestReplicationStoreIsAStableKernelBoundary(t *testing.T) {
	var _ ReplicationStore = replicationStoreProbe{}
}
