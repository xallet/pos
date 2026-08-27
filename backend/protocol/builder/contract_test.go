package builder

import "testing"

func TestScopedObservationCapabilityNormalizesBuilderID(t *testing.T) {
	if got := ScopedObservationCapability(" Python "); got != "builder.observe.python" {
		t.Fatalf("unexpected scoped Builder observation capability %q", got)
	}
}

func TestCandidateValidationRejectsEmptyCommands(t *testing.T) {
	if err := (Candidate{ID: "node", Commands: []string{"node"}}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []Candidate{
		{Commands: []string{"node"}},
		{ID: "node"},
		{ID: "node", Commands: []string{""}},
		{ID: "node", Commands: []string{"node"}, VersionArgs: []string{""}},
	} {
		if err := candidate.Validate(); err == nil {
			t.Fatalf("expected invalid candidate %+v", candidate)
		}
	}
}
