package kernel

import "time"

var _ LoadReplicaStore = loadReplicaStoreProbe{}

type loadReplicaStoreProbe struct{}

func (loadReplicaStoreProbe) ListLoadReplicaMembers(string) ([]LoadReplicaMemberRecord, error) {
	return nil, nil
}

func (loadReplicaStoreProbe) ReplaceLoadReplicaMembers(string, string, []LoadReplicaMemberRecord, time.Time) error {
	return nil
}
