package runtime

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/akive/xallet/backend/internal/display"
	displayprotocol "github.com/akive/xallet/backend/protocol/display"
	"github.com/akive/xallet/backend/sdk/displayprobe"
)

type DisplayRecordingStatus string

const (
	DisplayRecordingReady              DisplayRecordingStatus = "ready"
	DisplayRecordingPackageRequired    DisplayRecordingStatus = "package_required"
	DisplayRecordingPermissionRequired DisplayRecordingStatus = "capture_permission_required"
	DisplayRecordingUnsupported        DisplayRecordingStatus = "unsupported"
)

type DisplayRecordingCapability struct {
	Status           DisplayRecordingStatus    `json:"status"`
	EncoderAvailable bool                      `json:"encoderAvailable"`
	CaptureAvailable bool                      `json:"captureAvailable"`
	Permission       string                    `json:"permission"`
	Formats          []display.RecordingFormat `json:"formats,omitempty"`
	Message          string                    `json:"message,omitempty"`
	CheckedAt        time.Time                 `json:"checkedAt"`
}

func probeDisplayRecordingCapability(ctx context.Context, now time.Time) DisplayRecordingCapability {
	capability := DisplayRecordingCapability{CheckedAt: now, Permission: "not-required"}
	load, err := inspectHostLoad(ctx, "ffmpeg", now)
	if err != nil {
		capability.Status = DisplayRecordingUnsupported
		capability.Message = err.Error()
		return capability
	}
	if load.Status == HostLoadPackageRequired {
		capability.Status = DisplayRecordingPackageRequired
		capability.Message = load.Message
		return capability
	}
	capability.EncoderAvailable = load.Status == HostLoadReady
	capability.Formats = []display.RecordingFormat{display.RecordingMP4, display.RecordingWebM}
	if !capability.EncoderAvailable {
		capability.Status = DisplayRecordingUnsupported
		capability.Message = "ffmpeg is not ready"
		return capability
	}
	probe := displayprobe.New(displayprobe.Config{
		LookPath:   hostLoadLookPath,
		ObservedAt: func() time.Time { return now },
	}).Observe()
	return displayRecordingCapability(displayprotocol.RecordingCapability{
		Status: probe.Recording.Status, EncoderAvailable: probe.Recording.EncoderAvailable,
		CaptureAvailable: probe.Recording.CaptureAvailable, Permission: probe.Recording.Permission,
		Formats: probe.Recording.Formats, Message: probe.Recording.Message,
		CheckedAt: probe.Recording.CheckedAt,
	})
}

func (s *Server) displayRecordingCapability(ctx context.Context) DisplayRecordingCapability {
	if s != nil && s.supervisor != nil {
		if probe, err := s.supervisor.ObserveHostDisplay(ctx, time.Now().UTC()); err == nil {
			return probe.Recording
		}
	}
	if s != nil && s.RuntimeComposition().Configured {
		return DisplayRecordingCapability{
			Status: DisplayRecordingUnsupported, Permission: "not-available", CheckedAt: time.Now().UTC(),
			Message: "display observer Organizer Package is not selected",
		}
	}
	return probeDisplayRecordingCapability(ctx, time.Now().UTC())
}

func (s *Server) handleDisplayCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/display/capabilities" || r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, s.displayRecordingCapability(r.Context()), http.StatusOK)
}

type displayRecordingCapabilityError struct{ Capability DisplayRecordingCapability }

func (e *displayRecordingCapabilityError) Error() string {
	return fmt.Sprintf("display recording unavailable (%s): %s", e.Capability.Status, e.Capability.Message)
}
