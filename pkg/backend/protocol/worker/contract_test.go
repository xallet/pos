package worker

import (
	"testing"
	"time"
)

func TestEventRequiresSafeWorkerIdentity(t *testing.T) {
	event := NewEvent("event-1", "worker.completed", "xallet.io/script-runner", "worker:script/1", "completed", "done", time.Unix(10, 0).UTC(), map[string]any{"safe": true})
	if err := event.Validate(); err != nil {
		t.Fatal(err)
	}
	if event.Protocol != Version || event.Payload["safe"] != true {
		t.Fatalf("unexpected event: %+v", event)
	}

	event.WorkerID = ""
	if err := event.Validate(); err == nil {
		t.Fatal("expected missing Worker identity to fail validation")
	}
}

func TestEventDefaultsOccurrenceTime(t *testing.T) {
	event := NewEvent("event-1", "worker.started", "package", "worker", "running", "", time.Time{}, nil)
	if event.OccurredAt.IsZero() {
		t.Fatal("expected event occurrence time")
	}
}
