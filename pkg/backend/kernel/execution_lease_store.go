package kernel

import "time"

// ExecutionLease is the neutral coordination record used to admit one active
// executor for an action. Account and provider semantics are supplied by the
// runtime; the kernel contract carries only the lease identity and timing.
type ExecutionLease struct {
	ActionKey     string    `json:"actionKey"`
	AccountLinkID string    `json:"accountLinkId,omitempty"`
	HolderNodeID  string    `json:"holderNodeId"`
	Token         string    `json:"token"`
	ExpiresAt     time.Time `json:"expiresAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// ExecutionLeaseStore is the durable boundary for cross-node execution
// admission. Lease acquisition policy is expressed by the conditional claim;
// action-specific authority and replication remain runtime concerns.
type ExecutionLeaseStore interface {
	GetExecutionLease(actionKey string) (ExecutionLease, error)
	ClaimExecutionLease(ExecutionLease, time.Time) (bool, error)
	ReleaseExecutionLease(actionKey, holderNodeID string, now time.Time) error
	PutExecutionLease(ExecutionLease) error
}
