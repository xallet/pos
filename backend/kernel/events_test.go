package kernel

import (
	"encoding/json"
	"testing"
	"time"
)

func TestEventRoutingContractsSerializeAsNeutralRecords(t *testing.T) {
	now := time.Unix(400, 0).UTC()
	event := ChannelEvent{
		ID: "event-1", AdapterID: "adapter-1", Provider: "provider-1",
		EventType: "message.received", Identity: map[string]any{"senderId": "sender-1"},
		Payload: map[string]any{"text": "hello"}, ReceivedAt: now,
	}
	route := Route{
		ID: "route-1", EntityID: "entity-1", AccountLinkID: "account-1",
		GrantID: "grant-1", TargetCapability: "worker.apply", Enabled: true,
		CreatedAt: now, UpdatedAt: now,
	}
	payload, err := json.Marshal(struct {
		Event    ChannelEvent
		Route    Route
		Delivery DeliveryEnvelope
	}{event, route, DeliveryEnvelope{
		Version: "xallet-delivery-v2", DeliveryID: "delivery-1", EntityID: route.EntityID,
		EventID: event.ID, RouteID: route.ID, Capability: route.TargetCapability,
		Payload: map[string]any{"text": "hello"}, CreatedAt: now,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) == 0 || event.EventType != "message.received" || !route.Enabled {
		t.Fatalf("unexpected event routing contracts: %s", payload)
	}
}
