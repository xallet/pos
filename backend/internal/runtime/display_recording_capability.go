package runtime

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/akive/xallet/backend/internal/display"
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
	capability.CaptureAvailable, capability.Permission, capability.Message = displayCaptureReadiness()
	if !capability.CaptureAvailable {
		capability.Status = DisplayRecordingUnsupported
		if capability.Message == "" {
			capability.Message = "host display capture is unavailable"
		}
		return capability
	}
	if capability.Permission != "not-required" {
		capability.Status = DisplayRecordingPermissionRequired
		return capability
	}
	capability.Status = DisplayRecordingReady
	capability.Message = "display recording is ready"
	return capability
}

func displayCaptureReadiness() (bool, string, string) {
	switch runtime.GOOS {
	case "darwin":
		available, reason := probeHostDarwinDisplay()
		if !available {
			return false, "not-available", reason
		}
		return true, "macos.screen-recording", "grant Screen Recording permission to xalletd"
	case "windows":
		available, reason := probeHostWindowsDisplay()
		return available, "not-required", reason
	case "linux":
		x11 := probeHostX11Display()
		if x11.Available {
			return true, "not-required", ""
		}
		wayland := probeHostWaylandDisplay()
		if wayland.Available {
			return true, "linux.pipewire-portal", "approve screen capture through the desktop portal"
		}
		return false, "not-available", strings.TrimSpace(x11.Reason + "; " + wayland.Reason)
	default:
		return false, "not-available", fmt.Sprintf("display capture is unsupported on %s", runtime.GOOS)
	}
}

func (s *Server) handleDisplayCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/display/capabilities" || r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, probeDisplayRecordingCapability(r.Context(), time.Now().UTC()), http.StatusOK)
}

type displayRecordingCapabilityError struct{ Capability DisplayRecordingCapability }

func (e *displayRecordingCapabilityError) Error() string {
	return fmt.Sprintf("display recording unavailable (%s): %s", e.Capability.Status, e.Capability.Message)
}
