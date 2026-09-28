package kernel

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPlanControlEventSelectsAndProjectsNeutralPayload(t *testing.T) {
	now := time.Date(2026, time.September, 26, 15, 0, 0, 0, time.FixedZone("test", 2*60*60))
	payload := map[string]any{
		"schema":     "xallet.worker.v1",
		"eventId":    "event-1",
		"type":       "worker.completed",
		"packageId":  "xallet.io/script-runner",
		"workerId":   "worker-1",
		"loadId":     "load-1",
		"status":     "completed",
		"nodeId":     "node-1",
		"occurredAt": now,
		"message":    "private Worker diagnostic",
		"payload":    map[string]any{"capturedText": "private content"},
		"sessionRef": "secret/session/reference",
		"path":       "/private/native/path",
	}
	event, selected, err := PlanControlEvent(ControlEvent{
		EntityID: " entity-1 ", NodeID: " node-1 ", Kind: ControlEventKind(" WORKER_EVENT "),
		Payload: payload, OccurredAt: now,
	})
	if err != nil || !selected {
		t.Fatalf("plan Worker control event: selected=%t err=%v", selected, err)
	}
	if event.EntityID != "entity-1" || event.NodeID != "node-1" || event.Kind != ControlEventWorkerEvent || !event.OccurredAt.Equal(now.UTC()) || event.OccurredAt.Location() != time.UTC {
		t.Fatalf("control event was not normalized: %+v", event)
	}
	for _, key := range []string{"message", "payload", "sessionRef", "path"} {
		if _, retained := event.Payload[key]; retained {
			t.Fatalf("control event retained private %s: %#v", key, event.Payload)
		}
	}
	if event.Payload["eventId"] != "event-1" || event.Payload["loadId"] != "load-1" || event.Payload["occurredAt"] != now.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("control event lost neutral fields: %#v", event.Payload)
	}
	if payload["message"] != "private Worker diagnostic" {
		t.Fatal("control event projection mutated the caller payload")
	}
}

func TestPlanControlEventKeepsLinkContextContractAndDropsBindingRecord(t *testing.T) {
	now := time.Now().UTC()
	link, selected, err := PlanControlEvent(ControlEvent{
		EntityID: "entity-1", Kind: ControlEventLinkContextAvailable, OccurredAt: now,
		Payload: map[string]any{
			"packageId": "xallet.io/browser-link", "contextId": "context-1",
			"capabilities": []any{"link.context", "browser.tabs"}, "providerPayload": map[string]any{"private": true},
		},
	})
	if err != nil || !selected {
		t.Fatalf("plan Link context event: selected=%t err=%v", selected, err)
	}
	capabilities, ok := link.Payload["capabilities"].([]string)
	if !ok || len(capabilities) != 2 || capabilities[0] != "link.context" || link.Payload["contextId"] != "context-1" {
		t.Fatalf("Link context contract was not retained: %#v", link.Payload)
	}
	if _, retained := link.Payload["providerPayload"]; retained {
		t.Fatalf("Link provider payload leaked: %#v", link.Payload)
	}

	binding, selected, err := PlanControlEvent(ControlEvent{
		EntityID: "entity-1", Kind: ControlEventAccountBindingUpdated, OccurredAt: now,
		Payload: map[string]any{
			"bindingId": "binding-1", "accountLinkId": "account-1", "nodeId": "node-1", "status": BindingOnline,
			"binding": map[string]any{"sessionRef": "private", "metadata": map[string]any{"token": "secret"}},
		},
	})
	if err != nil || !selected || binding.Payload["bindingId"] != "binding-1" || binding.Payload["accountLinkId"] != "account-1" {
		t.Fatalf("plan account binding event: selected=%t event=%+v err=%v", selected, binding, err)
	}
	if _, retained := binding.Payload["binding"]; retained {
		t.Fatalf("full binding record leaked: %#v", binding.Payload)
	}
}

func TestPlanControlEventRejectsUnknownAndMalformedCandidates(t *testing.T) {
	if _, selected, err := PlanControlEvent(ControlEvent{EntityID: "entity-1", Kind: "PROVIDER_PAYLOAD", OccurredAt: time.Now()}); err != nil || selected {
		t.Fatalf("unknown event selected: selected=%t err=%v", selected, err)
	}
	if _, selected, err := PlanControlEvent(ControlEvent{Kind: ControlEventEntityUpdated, OccurredAt: time.Now()}); !selected || !errors.Is(err, ErrInvalidControlEvent) {
		t.Fatalf("malformed selected event not rejected: selected=%t err=%v", selected, err)
	}
	event, selected, err := PlanControlEvent(ControlEvent{
		EntityID: "entity-1", Kind: ControlEventWorkerEvent, OccurredAt: time.Now(),
		Payload: map[string]any{"status": strings.Repeat("x", maxAuditScalarLength+1)},
	})
	if err != nil || !selected || event.Payload != nil {
		t.Fatalf("oversized field was not omitted: selected=%t event=%+v err=%v", selected, event, err)
	}
}

func TestPlanControlEventIngestionNormalizesProvenanceAndReplay(t *testing.T) {
	now := time.Date(2026, time.September, 26, 14, 0, 0, 0, time.UTC)
	source := NodeRecord{NodeID: "sync-1", EntityID: "entity-1", PeerRole: PeerRoleSync, TrustLevel: NodeTrustPaired}
	plan, err := PlanControlEventIngestion(ControlEventIngestionRequest{
		Source: source,
		Batch: SyncEventBatchInput{SourceNodeID: source.NodeID, Events: []ControlEvent{
			{ID: "known-1", EntityID: source.EntityID, Kind: ControlEventNodeSeen},
			{ID: "new-1", EntityID: source.EntityID, Kind: ControlEventWorkerEvent},
			{ID: "new-1", EntityID: source.EntityID, Kind: ControlEventWorkerEvent},
		}},
		KnownSourceEventIDs: []string{"known-1"}, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Events) != 1 || len(plan.Duplicates) != 2 || plan.Events[0].ID != "" || plan.Events[0].SourceEventID != "new-1" || plan.Events[0].SourceNodeID != source.NodeID || plan.Events[0].NodeID != source.NodeID || !plan.Events[0].OccurredAt.Equal(now) {
		t.Fatalf("unexpected ingestion plan: %+v", plan)
	}
	if plan.Source.SyncCursor != "new-1" || !plan.Source.LastSeen.Equal(now) || !plan.Source.UpdatedAt.Equal(now) {
		t.Fatalf("source cursor was not advanced: %+v", plan.Source)
	}
}

func TestPlanControlEventIngestionRejectsTrustAndEntityViolations(t *testing.T) {
	now := time.Now().UTC()
	source := NodeRecord{NodeID: "sync-1", EntityID: "entity-1", TrustLevel: NodeTrustUntrusted}
	request := ControlEventIngestionRequest{Source: source, Batch: SyncEventBatchInput{SourceNodeID: source.NodeID, Events: []ControlEvent{{ID: "event-1", EntityID: source.EntityID, Kind: ControlEventNodeSeen}}}, Now: now}
	if _, err := PlanControlEventIngestion(request); !errors.Is(err, ErrNodeTrustInsufficient) {
		t.Fatalf("untrusted source error = %v", err)
	}
	request.Source.TrustLevel = NodeTrustTrusted
	request.Batch.Events[0].EntityID = "other-entity"
	if _, err := PlanControlEventIngestion(request); !errors.Is(err, ErrInvalidControlEvent) {
		t.Fatalf("cross-Entity event error = %v", err)
	}
	request.Batch.Events[0].EntityID = source.EntityID
	request.Batch.SourceNodeID = "other-node"
	if _, err := PlanControlEventIngestion(request); !errors.Is(err, ErrInvalidControlEvent) {
		t.Fatalf("source mismatch error = %v", err)
	}
}

func TestPlanControlEventIngestionRequiresBoundedValidEvents(t *testing.T) {
	source := NodeRecord{NodeID: "sync-1", EntityID: "entity-1", TrustLevel: NodeTrustTrusted}
	request := ControlEventIngestionRequest{Source: source, Batch: SyncEventBatchInput{SourceNodeID: source.NodeID}, Now: time.Now()}
	if _, err := PlanControlEventIngestion(request); !errors.Is(err, ErrInvalidControlEvent) {
		t.Fatalf("empty batch error = %v", err)
	}
	request.Batch.Events = []ControlEvent{{ID: "event\n1", EntityID: source.EntityID, Kind: ControlEventNodeSeen}}
	if _, err := PlanControlEventIngestion(request); !errors.Is(err, ErrInvalidControlEvent) {
		t.Fatalf("control-character id error = %v", err)
	}
	request.Batch.Events = []ControlEvent{{ID: "event-1", EntityID: source.EntityID, Kind: "PROVIDER_PAYLOAD", OccurredAt: time.Now()}}
	if _, err := PlanControlEventIngestion(request); !errors.Is(err, ErrInvalidControlEvent) {
		t.Fatalf("unselected kind error = %v", err)
	}
}
