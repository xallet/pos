package kernel

import "testing"

func TestIdentifyEventSeparatesSemanticAndObservedPayloadIdentity(t *testing.T) {
	account := AccountLink{Provider: "mail", ProviderAccountID: "account-1"}
	event := ChannelEvent{
		ID: "event-1", AdapterID: "desktop", EventType: "message",
		Identity: map[string]any{"conversation": "thread-1"},
		Payload:  map[string]any{"native": "desktop"},
	}
	other := event
	other.ID = "event-2"
	other.AdapterID = "cloud"
	other.Payload = map[string]any{"native": "cloud"}

	first := IdentifyEvent("entity-1", account, event)
	second := IdentifyEvent("entity-1", account, other)
	if first.ContentID != second.ContentID {
		t.Fatalf("semantic observations should share content identity")
	}
	if first.PayloadID == second.PayloadID || first.Strength != "semantic" {
		t.Fatalf("observed payload identity was not kept separate: first=%+v second=%+v", first, second)
	}
}
