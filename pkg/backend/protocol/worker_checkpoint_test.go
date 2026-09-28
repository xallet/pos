package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWorkerCheckpointIsBoundedAndDigestChecked(t *testing.T) {
	checkpoint, err := NewWorkerCheckpoint("worker:site", "package:site", "1", json.RawMessage(`{"cursor":4}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkpoint.Validate(); err != nil {
		t.Fatal(err)
	}
	checkpoint.Data = json.RawMessage(`{"cursor":5}`)
	if err := checkpoint.Validate(); err == nil {
		t.Fatal("expected checkpoint digest mismatch")
	}
}

func TestWorkerCheckpointRejectsOversizedData(t *testing.T) {
	data := json.RawMessage(`"` + strings.Repeat("x", MaxWorkerCheckpointBytes) + `"`)
	if _, err := NewWorkerCheckpoint("worker:site", "package:site", "1", data); err == nil {
		t.Fatal("expected oversized checkpoint to be rejected")
	}
}
