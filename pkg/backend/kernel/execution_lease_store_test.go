package kernel

import (
	"testing"
	"time"
)

type executionLeaseStoreProbe struct{}

func (executionLeaseStoreProbe) GetExecutionLease(string) (ExecutionLease, error) {
	return ExecutionLease{}, nil
}
func (executionLeaseStoreProbe) ClaimExecutionLease(ExecutionLease, time.Time) (bool, error) {
	return false, nil
}
func (executionLeaseStoreProbe) ReleaseExecutionLease(string, string, time.Time) error { return nil }
func (executionLeaseStoreProbe) PutExecutionLease(ExecutionLease) error                { return nil }

func TestExecutionLeaseStoreIsAStableKernelBoundary(t *testing.T) {
	var _ ExecutionLeaseStore = executionLeaseStoreProbe{}
}
