package kernel

import "time"

// LoadReplicaMemberRecord is the neutral durable membership row for a
// cross-host Worker replica set. Placement details are resolved separately by
// runtime policy.
type LoadReplicaMemberRecord struct {
	ParentLoadID string    `json:"parentLoadId"`
	Ordinal      int       `json:"ordinal"`
	LoadID       string    `json:"loadId"`
	ServiceID    string    `json:"serviceId"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// LoadReplicaStore is the persistence boundary for Worker replica
// membership. Runtime retains scaling limits, candidate selection, and
// placement joins.
type LoadReplicaStore interface {
	ListLoadReplicaMembers(parentLoadID string) ([]LoadReplicaMemberRecord, error)
	ReplaceLoadReplicaMembers(parentLoadID, serviceID string, members []LoadReplicaMemberRecord, updatedAt time.Time) error
}
