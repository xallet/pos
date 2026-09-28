package runtime

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newRoutingTestStore(t *testing.T) (*Store, *ControlPlane) {
	t.Helper()
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.ControlPlane().Close() })
	return store, store.ControlPlane()
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestRoutingQuarantinesUnknownAccountAndLinksIt(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Ada"}); err != nil {
		t.Fatal(err)
	}
	event := store.IngestEvent(ChannelEventInput{ID: "event-1", AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct-1", EventType: "message", Text: "hello"})
	if err := control.RouteEvent(event); err != nil {
		t.Fatal(err)
	}
	items, err := control.ListQuarantine()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Reason != "account_not_linked" {
		t.Fatalf("unexpected quarantine: %#v", items)
	}
	account, err := control.LinkQuarantined(event.ID, AccountLinkInput{AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct-1", Label: "Personal", Status: AccountActive})
	if err != nil {
		t.Fatal(err)
	}
	if account.EntityID != "entity-1" {
		t.Fatalf("wrong entity: %s", account.EntityID)
	}
	items, _ = control.ListQuarantine()
	if items[0].ResolvedAt == nil {
		t.Fatal("expected quarantine to resolve")
	}
}

func TestRoutingApprovalRedactionSignatureAndIdempotency(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Ada"}); err != nil {
		t.Fatal(err)
	}
	account, err := control.UpsertAccount(AccountLinkInput{AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct-1", Label: "Personal", Status: AccountActive})
	if err != nil {
		t.Fatal(err)
	}
	node, err := store.UpsertNode(NodeRecordInput{NodeID: "node-z", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "test", Capabilities: []string{"message.receive"}, TrustLevel: NodeTrustTrusted})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan *http.Request, 1)
	bodyReceived := make(chan []byte, 1)
	control.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		payload, _ := io.ReadAll(r.Body)
		received <- r
		bodyReceived <- payload
		return &http.Response{StatusCode: http.StatusNoContent, Status: "204 No Content", Body: io.NopCloser(strings.NewReader("")), Header: make(http.Header)}, nil
	})
	if _, err = control.UpsertEndpoint(node.NodeID, NodeEndpointInput{Capability: "message.receive", URL: "http://127.0.0.1:18080/deliver"}); err != nil {
		t.Fatal(err)
	}
	grant, err := control.UpsertGrant(GrantInput{Name: "Minimal message", AccountLinkID: account.ID, EventTypes: []string{"message"}, AllowedFields: []string{"provider", "eventType", "text", "payload.safe"}, Approval: ApprovalEveryTime})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = control.UpsertRoute(RouteInput{Name: "Deliver message", AccountLinkID: account.ID, EventType: "message", GrantID: grant.ID, TargetCapability: "message.receive", TargetPlacement: NodePlacementDevice}); err != nil {
		t.Fatal(err)
	}
	event := store.IngestEvent(ChannelEventInput{ID: "event-1", AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct-1", EventType: "message", Text: "hello", Payload: map[string]any{"safe": "yes", "secret": "no"}})
	if err = control.RouteEvent(event); err != nil {
		t.Fatal(err)
	}
	if err = control.RouteEvent(event); err != nil {
		t.Fatal(err)
	}
	deliveries, err := control.ListDeliveries()
	if err != nil {
		t.Fatal(err)
	}
	if len(deliveries) != 1 {
		t.Fatalf("expected idempotent delivery, got %d", len(deliveries))
	}
	if deliveries[0].Status != DeliveryPendingApproval {
		t.Fatalf("unexpected status %s", deliveries[0].Status)
	}
	if _, err = control.ApproveDelivery(deliveries[0].ID); err != nil {
		t.Fatal(err)
	}
	worked, err := control.deliverNext(t.Context())
	if err != nil || !worked {
		t.Fatalf("delivery work failed: worked=%v err=%v", worked, err)
	}
	req := <-received
	body := <-bodyReceived
	publicKey, _ := base64.RawStdEncoding.DecodeString(identity.PublicKey)
	signature, _ := base64.RawStdEncoding.DecodeString(req.Header.Get("X-Xallet-Signature"))
	if !ed25519.Verify(publicKey, body, signature) {
		t.Fatal("delivery signature did not verify")
	}
	var envelope DeliveryEnvelope
	if err = json.Unmarshal(body, &envelope); err != nil {
		t.Fatal(err)
	}
	payloadData, _ := json.Marshal(envelope.Payload)
	if string(payloadData) != `{"eventType":"message","payload":{"safe":"yes"},"provider":"telegram","text":"hello"}` {
		t.Fatalf("unexpected redacted payload: %s", payloadData)
	}
	final, err := control.GetDelivery(deliveries[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != DeliveryDelivered || final.AttemptCount != 1 {
		t.Fatalf("unexpected final delivery: %#v", final)
	}
}

func TestRoutingRetriesTransientFailure(t *testing.T) {
	store, control := newRoutingTestStore(t)
	clock := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	control.now = func() time.Time { return clock }
	_, _ = control.PutEntity(EntityInput{ID: "entity-1", DisplayName: "Ada"})
	account, _ := control.UpsertAccount(AccountLinkInput{AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct", Label: "A", Status: AccountActive})
	node, _ := store.UpsertNode(NodeRecordInput{NodeID: "node-1", EntityID: "entity-1", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "test", TrustLevel: NodeTrustPaired})
	control.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Status: "503 Service Unavailable", Body: io.NopCloser(strings.NewReader("busy")), Header: make(http.Header)}, nil
	})
	_, _ = control.UpsertEndpoint(node.NodeID, NodeEndpointInput{Capability: "receive", URL: "http://127.0.0.1:18080/deliver"})
	grant, _ := control.UpsertGrant(GrantInput{Name: "Auto", AccountLinkID: account.ID, EventTypes: []string{"message"}, AllowedFields: []string{"text"}, Approval: ApprovalAutomatic})
	_, _ = control.UpsertRoute(RouteInput{Name: "R", AccountLinkID: account.ID, GrantID: grant.ID, TargetCapability: "receive"})
	event := store.IngestEvent(ChannelEventInput{ID: "retry-event", AdapterID: "telegram", Provider: "telegram", ProviderAccountID: "acct", EventType: "message", Text: "hello"})
	if err := control.RouteEvent(event); err != nil {
		t.Fatal(err)
	}
	if worked, err := control.deliverNext(t.Context()); err != nil || !worked {
		t.Fatalf("work: %v %v", worked, err)
	}
	values, _ := control.ListDeliveries()
	if values[0].Status != DeliveryRetryWait || values[0].NextAttemptAt == nil || !values[0].NextAttemptAt.Equal(clock.Add(5*time.Second)) {
		t.Fatalf("unexpected retry: %#v", values[0])
	}
}

func TestLegacyMultipleEntitiesAreRejected(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.UpsertNode(NodeRecordInput{NodeID: "a", EntityID: "one", NodeKind: NodeKindHost, PeerRole: PeerRoleMain, Placement: NodePlacementDevice, Platform: "test"})
	_, _ = store.UpsertNode(NodeRecordInput{NodeID: "b", EntityID: "two", PeerRole: PeerRoleLink, Placement: NodePlacementDevice, Platform: "test"})
	_ = store.ControlPlane().Close()
	_, err = NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err == nil {
		t.Fatal("expected multi-entity migration failure")
	}
}
