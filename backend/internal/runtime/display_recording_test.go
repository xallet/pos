package runtime

import (
	"context"
	"os"
	"testing"

	"github.com/akive/xallet/backend/internal/display"
)

func TestStopDisplayRecordingFinalizesArtifact(t *testing.T) {
	path := t.TempDir() + "/recording.webm"
	if err := os.WriteFile(path, []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := &Server{
		displayRecordings:  map[string]displayRecordingRecord{},
		displayArtifacts:   map[string]displayArtifactRecord{},
		displayArtifactDir: t.TempDir(),
	}
	server.displayRecordings["recording-one"] = displayRecordingRecord{
		Recording: display.Recording{ID: "recording-one", SurfaceID: "surface-one", Format: display.RecordingWebM},
		Path:      path,
		Stop:      func(context.Context) error { return nil },
	}
	recording, err := server.stopDisplayRecording(context.Background(), "recording-one")
	if err != nil {
		t.Fatal(err)
	}
	if recording.Status != "stopped" || recording.Artifact == nil || recording.Artifact.MediaType != "video/webm" {
		t.Fatalf("recording = %#v", recording)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("recording source still exists: %v", err)
	}
}
