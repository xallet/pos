package kernel

import "testing"

func TestPlanEventDeliveriesAppliesGrantProjectionAndApproval(t *testing.T) {
	event := ChannelEvent{
		ID: "event-1", ContentID: "content-1", EventType: "message.received",
		Provider: "mail", Payload: map[string]any{"secret": "hidden", "text": "hello"},
	}
	request := EventRoutingRequest{
		EntityID: "entity-1",
		Account:  AccountLink{ID: "account-1", EntityID: "entity-1", Status: AccountActive},
		Event:    event,
		Candidates: []EventRouteCandidate{{
			Route: Route{
				ID: "route-1", EntityID: "entity-1", AccountLinkID: "account-1",
				GrantID: "grant-1", EventType: "message.received",
				TargetCapability: "worker.apply", Enabled: true,
			},
			Grant: Grant{
				ID: "grant-1", EntityID: "entity-1", AccountLinkID: "account-1",
				EventTypes:    []string{"message.received"},
				AllowedFields: []string{"eventType", "payload.text"},
				Approval:      ApprovalEveryTime, Enabled: true,
			},
		}},
	}

	plans, err := PlanEventDeliveries(request)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].Status != DeliveryPendingApproval {
		t.Fatalf("unexpected delivery plans: %+v", plans)
	}
	payload, ok := plans[0].Envelope.Payload["payload"].(map[string]any)
	if !ok || payload["text"] != "hello" {
		t.Fatalf("grant projection missing: %+v", plans[0].Envelope.Payload)
	}
	if _, leaked := payload["secret"]; leaked {
		t.Fatalf("grant projection leaked source payload: %+v", payload)
	}
}

func TestPlanEventDeliveriesRejectsMismatchedRoutes(t *testing.T) {
	request := EventRoutingRequest{
		EntityID: "entity-1",
		Account:  AccountLink{ID: "account-1", EntityID: "entity-1", Status: AccountActive},
		Event:    ChannelEvent{ContentID: "content-1", EventType: "message.received"},
		Candidates: []EventRouteCandidate{{
			Route: Route{
				ID: "route-1", EntityID: "entity-1", AccountLinkID: "account-1",
				GrantID: "grant-1", TargetCapability: "worker.apply", Enabled: true,
			},
			Grant: Grant{
				ID: "grant-1", EntityID: "entity-1", AccountLinkID: "account-1",
				EventTypes: []string{"other.event"}, Enabled: true,
			},
		}},
	}
	plans, err := PlanEventDeliveries(request)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 0 {
		t.Fatalf("mismatched grant should not produce a delivery: %+v", plans)
	}
}
