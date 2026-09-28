package runtime

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestDisplayRecordingCapabilityReportsMissingEncoder(t *testing.T) {
	original := hostLoadLookPath
	hostLoadLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	t.Cleanup(func() { hostLoadLookPath = original })

	capability := probeDisplayRecordingCapability(context.Background(), time.Unix(10, 0).UTC())
	if capability.Status != DisplayRecordingPackageRequired || capability.EncoderAvailable {
		t.Fatalf("capability = %#v", capability)
	}
}

func TestDisplayRecordingCapabilityIncludesFormatsWhenEncoderReady(t *testing.T) {
	original := hostLoadLookPath
	hostLoadLookPath = func(string) (string, error) { return "/usr/bin/ffmpeg", nil }
	t.Cleanup(func() { hostLoadLookPath = original })

	capability := probeDisplayRecordingCapability(context.Background(), time.Unix(10, 0).UTC())
	if !capability.EncoderAvailable || len(capability.Formats) != 2 {
		t.Fatalf("capability = %#v", capability)
	}
}
