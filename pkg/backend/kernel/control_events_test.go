package kernel

import (
	"encoding/json"
	"testing"
)

func TestControlEventSyncContractSerializesNeutralEvent(t *testing.T) {
	value := SyncEventBatchInput{
		SourceNodeID: "node-1",
		Events: []ControlEvent{{
			ID: "event-1", EntityID: "entity-1", NodeID: "node-1",
			Kind: ControlEventWorkerEvent, Payload: map[string]any{"status": "running"},
		}},
		Cursor: "cursor-1",
	}
	payload, err := json.Marshal(value)
	if err != nil || len(payload) == 0 {
		t.Fatalf("control event contract did not serialize: %v", err)
	}
}
