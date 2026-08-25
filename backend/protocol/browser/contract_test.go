package browser

import (
	"strings"
	"testing"
	"time"
)

func TestValidateCommandUsesStableCapabilityVocabulary(t *testing.T) {
	payload, err := ValidateCommand("browser.dom", map[string]any{
		"command": "extract_text", "payload": map[string]any{"selector": "main"},
	})
	if err != nil || !strings.Contains(string(payload), "extract_text") {
		t.Fatalf("unexpected browser command validation: %s err=%v", payload, err)
	}
	if _, err := ValidateCommand("browser.tabs", map[string]any{"command": "run_script"}); err == nil {
		t.Fatal("expected capability mismatch to be rejected")
	}
}

func TestSigningPayloadsRemainCrossLanguageStable(t *testing.T) {
	occurredAt := time.Date(2026, time.August, 25, 12, 34, 56, 123456789, time.FixedZone("test", 3600))
	poll := PollSigningPayload(InboxPollRequest{NodeID: "node-1", ContextID: "context-1", OccurredAt: occurredAt})
	if !strings.Contains(poll, "2026-08-25T11:34:56.123456789Z") {
		t.Fatalf("unexpected UTC poll timestamp: %q", poll)
	}
	result := ResultSigningPayload(InboxResultRequest{NodeID: "node-1", ContextID: "context-1", CommandID: "command-1", Success: true, ResultJSON: `{"ok":true}`, OccurredAt: occurredAt})
	if !strings.HasPrefix(result, "xallet-browser-inbox-result-v1\nnode-1\ncontext-1\ncommand-1\ntrue\n") {
		t.Fatalf("unexpected result signing payload: %q", result)
	}
}
