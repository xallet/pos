package runtime

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCIDV1ShapeAndDeterminism(t *testing.T) {
	first := cidV1(cidCodecDagJSON, []byte(`{"a":1}`))
	second := cidV1(cidCodecDagJSON, []byte(`{"a":1}`))
	changed := cidV1(cidCodecDagJSON, []byte(`{"a":2}`))
	if first != second || first == changed {
		t.Fatalf("CID determinism failed: first=%s second=%s changed=%s", first, second, changed)
	}
	if !strings.HasPrefix(first, "baguqeera") {
		t.Fatalf("expected CIDv1 dag-json sha2-256 prefix, got %s", first)
	}
}

func TestContentIdentitySeparatesObservationPayloadFromSemanticEvent(t *testing.T) {
	account := AccountLink{Provider: "whatsapp", ProviderAccountID: "+234"}
	identity := map[string]any{"conversation": "chat-1", "sender": "+1555", "messageTime": "2026-07-25T09:30:00Z", "text": "hello"}
	desktop := identifyEvent("entity-1", account, ChannelEvent{
		ID: "desktop-1", AdapterID: "baileys", ProviderEventID: "b-1",
		EventType: "message", Identity: identity,
		Payload: map[string]any{"message": map[string]any{"conversation": "hello"}},
	})
	cloud := identifyEvent("entity-1", account, ChannelEvent{
		ID: "cloud-1", AdapterID: "meta-webhook", ProviderEventID: "m-9",
		EventType: "message", Identity: identity,
		Payload: map[string]any{"entry": []any{map[string]any{"body": "hello"}}},
	})
	if desktop.ContentID != cloud.ContentID {
		t.Fatalf("semantic observations should share content ID: %s != %s", desktop.ContentID, cloud.ContentID)
	}
	if desktop.PayloadID == cloud.PayloadID {
		t.Fatalf("different adapter payloads should retain different payload CIDs")
	}
	if desktop.Strength != "semantic" || cloud.Strength != "semantic" {
		t.Fatalf("expected semantic identity strength, got %s and %s", desktop.Strength, cloud.Strength)
	}
}

func TestConservativeIdentityDoesNotCollapseRepeatedMessages(t *testing.T) {
	account := AccountLink{Provider: "whatsapp", ProviderAccountID: "+234"}
	base := ChannelEvent{
		ID: "one", AdapterID: "baileys", EventType: "message",
		ChannelID: "chat-1", SenderID: "+1555", Text: "hello",
		OccurredAt: time.Date(2026, 7, 25, 9, 30, 0, 0, time.UTC),
	}
	repeated := base
	repeated.ID = "two"
	repeated.OccurredAt = base.OccurredAt.Add(2 * time.Second)
	first := identifyEvent("entity-1", account, base)
	second := identifyEvent("entity-1", account, repeated)
	if first.ContentID == second.ContentID {
		t.Fatal("legitimate repeated messages at different provider times must remain separate")
	}
}

func TestUncertainIdentityFallsBackToObservation(t *testing.T) {
	account := AccountLink{Provider: "whatsapp", ProviderAccountID: "+234"}
	first := identifyEvent("entity-1", account, ChannelEvent{ID: "one", AdapterID: "a", EventType: "message", Text: "hello"})
	second := identifyEvent("entity-1", account, ChannelEvent{ID: "two", AdapterID: "b", EventType: "message", Text: "hello"})
	if first.ContentID == second.ContentID {
		t.Fatal("events without a stable identity must not be fuzzily deduplicated")
	}
	if first.Strength != "observation" || second.Strength != "observation" {
		t.Fatalf("expected observation fallback, got %s and %s", first.Strength, second.Strength)
	}
}

func TestCanonicalIdentityPersistsAcrossRestart(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	control := store.ControlPlane()
	if _, err = control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Ada"}); err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpsertAccount(AccountLinkInput{AdapterID: "telegram-a", Provider: "telegram", ProviderAccountID: "ada", Label: "Ada", Status: AccountActive}); err != nil {
		t.Fatal(err)
	}
	event := store.IngestEvent(ChannelEventInput{
		ID: "observation-1", AdapterID: "telegram-a", Provider: "telegram",
		ProviderAccountID: "ada", EventType: "message",
		Identity: map[string]any{"chat": "chat-1", "message": "message-1"},
		Payload:  map[string]any{"text": "hello"},
	})
	if err = control.RouteEvent(event); err != nil {
		t.Fatal(err)
	}
	values, err := control.ListCanonicalEvents(10)
	if err != nil || len(values) != 1 {
		t.Fatalf("canonical event before restart: values=%#v err=%v", values, err)
	}
	contentID := values[0].ContentID
	if err = control.Close(); err != nil {
		t.Fatal(err)
	}

	restarted, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.ControlPlane().Close() })
	value, observations, err := restarted.ControlPlane().GetCanonicalEvent(contentID)
	if err != nil {
		t.Fatal(err)
	}
	if value.ContentID != contentID || len(observations) != 1 || observations[0].PayloadCID == "" {
		t.Fatalf("canonical identity did not survive restart: event=%#v observations=%#v", value, observations)
	}
}
