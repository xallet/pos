package kernel

import "time"

// LoadStateRecord is the neutral final state for one locally reconciled
// Worker Load. Runtime-specific process, VM, and provider diagnostics remain
// outside this contract; the kernel owns the portable desired/observed result
// that interfaces, replication, and reconciliation consumers can rely on.
type LoadStateRecord struct {
	LoadID           string    `json:"loadId"`
	ServiceID        string    `json:"serviceId"`
	BuilderPackageID string    `json:"builderPackageId,omitempty"`
	DesiredStatus    string    `json:"desiredStatus"`
	Status           string    `json:"status"`
	HealthStatus     string    `json:"healthStatus"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

// LoadStateStore is the kernel-owned durable boundary for a Load's final
// desired and observed state. Runtime decides how a Package reaches that
// state; Packages do not receive access to this store.
type LoadStateStore interface {
	GetLoadState(loadID string) (LoadStateRecord, error)
	ListLoadStates() ([]LoadStateRecord, error)
	PutLoadState(LoadStateRecord) error
	DeleteLoadState(loadID string) error
}
