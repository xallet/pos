package builder

import "testing"

func TestScopedObservationCapabilityNormalizesBuilderID(t *testing.T) {
	if got := ScopedObservationCapability(" Python "); got != "builder.observe.python" {
		t.Fatalf("unexpected scoped Builder observation capability %q", got)
	}
}
