package kernel

import "testing"

type auditStoreProbe struct{}

func (auditStoreProbe) ListAuditEntries(string, int) ([]AuditEntry, error) { return nil, nil }
func (auditStoreProbe) AppendAuditEntry(AuditEntry) error                  { return nil }

func TestAuditStoreIsAStableKernelBoundary(t *testing.T) {
	var _ AuditStore = auditStoreProbe{}
}
