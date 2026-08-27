package link

import (
	"strings"
	"testing"
	"time"
)

func TestSigningPayloadIsProviderNeutral(t *testing.T) {
	now := time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC)
	poll := PollSigningPayload(PollRequest{NodeID: "link-node", ContextID: "context", OccurredAt: now})
	if strings.Contains(poll, "browser") {
		t.Fatalf("link poll payload contains provider vocabulary: %q", poll)
	}
	result := ResultSigningPayload(ResultRequest{NodeID: "link-node", ContextID: "context", CommandID: "command", ResultJSON: `{}`, OccurredAt: now})
	if !strings.HasPrefix(result, Version+":result\n") {
		t.Fatalf("unexpected result payload: %q", result)
	}
}
