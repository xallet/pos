package runtime

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestInspectHostLoadReady(t *testing.T) {
	original := hostLoadLookPath
	hostLoadLookPath = func(string) (string, error) { return "/opt/homebrew/bin/ffmpeg", nil }
	t.Cleanup(func() { hostLoadLookPath = original })

	load, err := inspectHostLoad(context.Background(), "ffmpeg", time.Unix(10, 0).UTC())
	if err != nil {
		t.Fatal(err)
	}
	if load.Status != HostLoadReady || load.Path == "" || load.Capabilities[0] != "display.recording.mp4" {
		t.Fatalf("load = %#v", load)
	}
}

func TestInspectHostLoadPackageRequired(t *testing.T) {
	original := hostLoadLookPath
	hostLoadLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { hostLoadLookPath = original })

	load, err := inspectHostLoad(context.Background(), "ffmpeg", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if load.Status != HostLoadPackageRequired || load.Message != "install package ffmpeg" {
		t.Fatalf("load = %#v", load)
	}
}

func TestInspectHostLoadUnknown(t *testing.T) {
	_, err := inspectHostLoad(context.Background(), "missing", time.Now().UTC())
	if err == nil || !strings.Contains(err.Error(), "host load missing was not found") {
		t.Fatalf("error = %v", err)
	}
}
