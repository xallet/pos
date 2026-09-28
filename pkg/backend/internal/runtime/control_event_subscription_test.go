package runtime

import (
	"context"
	"testing"
	"time"
)

func TestStoreWaitForControlEventsWakesOnNewCursorEvent(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	result := make(chan []ControlEvent, 1)
	errResult := make(chan error, 1)
	go func() {
		events, err := store.WaitForControlEvents(context.Background(), "", 10)
		result <- events
		errResult <- err
	}()

	time.Sleep(10 * time.Millisecond)
	store.mu.Lock()
	store.appendControlEventLocked(ControlEvent{EntityID: "entity-1", Kind: ControlEventWorkerEvent})
	store.mu.Unlock()

	select {
	case err := <-errResult:
		if err != nil {
			t.Fatal(err)
		}
		events := <-result
		if len(events) != 1 || events[0].Kind != ControlEventWorkerEvent {
			t.Fatalf("unexpected subscribed events: %+v", events)
		}
	case <-time.After(time.Second):
		t.Fatal("control event subscription did not wake")
	}
}

func TestStoreWaitForControlEventsHonorsContextDeadline(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if events, err := store.WaitForControlEvents(ctx, "", 10); err == nil || len(events) != 0 {
		t.Fatalf("expected bounded empty subscription, events=%+v err=%v", events, err)
	}
}
