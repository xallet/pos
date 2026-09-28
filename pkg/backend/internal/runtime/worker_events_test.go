package runtime

import (
	"testing"
	"time"

	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	workerprotocol "github.com/xallet/xallet/protocol/worker"
)

func TestSupervisorPersistsWorkerEventsWithKernelPlacement(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-worker-events", DisplayName: "Worker Events"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	event := workerprotocol.NewEvent(
		"event-1", "worker.completed", "xallet.io/script-runner", "worker:script/1",
		"completed", "Worker completed", time.Now().UTC(), map[string]any{"safe": true},
	)
	supervisor.publishWorkerEvents(Manifest{ID: "load-1", WorkerID: event.WorkerID}, pluginprotocol.Result{Events: []workerprotocol.Event{event}})
	supervisor.publishWorkerEvents(Manifest{ID: "load-1", WorkerID: event.WorkerID}, pluginprotocol.Result{Events: []workerprotocol.Event{event}})

	events := store.ListControlEvents("", 20)
	workerEvents := make([]ControlEvent, 0, len(events))
	for _, candidate := range events {
		if candidate.Kind == ControlEventWorkerEvent {
			workerEvents = append(workerEvents, candidate)
		}
	}
	if len(workerEvents) != 1 {
		t.Fatalf("expected one deduplicated Worker event, got %+v", events)
	}
	if workerEvents[0].NodeID == "" || workerEvents[0].EntityID != "entity-worker-events" {
		t.Fatalf("kernel placement was not attached: %+v", workerEvents[0])
	}
	if workerEvents[0].Payload["eventId"] != "event-1" || workerEvents[0].Payload["loadId"] != "load-1" {
		t.Fatalf("unexpected Worker event payload: %+v", workerEvents[0].Payload)
	}
	if _, exposed := workerEvents[0].Payload["message"]; exposed {
		t.Fatalf("Worker diagnostic message reached the control stream: %+v", workerEvents[0].Payload)
	}
	if _, exposed := workerEvents[0].Payload["payload"]; exposed {
		t.Fatalf("arbitrary Worker payload reached the control stream: %+v", workerEvents[0].Payload)
	}
}
