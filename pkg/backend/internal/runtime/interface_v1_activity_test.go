package runtime

import (
	"testing"
	"time"
)

func TestHostCapabilityAuditUsesProductActivityLanguage(t *testing.T) {
	tests := []struct {
		kind      string
		wantKind  string
		wantTitle string
	}{
		{kind: "HOST_CAPABILITY_ALLOWED", wantKind: "worker.capability_allowed", wantTitle: "Xallet allowed protected work"},
		{kind: "HOST_CAPABILITY_DENIED", wantKind: "worker.capability_denied", wantTitle: "Xallet blocked protected work"},
	}
	for _, test := range tests {
		t.Run(test.kind, func(t *testing.T) {
			activity := v1ActivityFromAudit(AuditEntry{ID: "audit", Kind: test.kind, ResourceID: "load", OccurredAt: time.Now()})
			if activity.Kind != test.wantKind || activity.Title != test.wantTitle || activity.Subject != "load" {
				t.Fatalf("unexpected Activity projection: %+v", activity)
			}
		})
	}
}
