package runtime

import (
	"context"
	"time"

	"github.com/akive/xallet/backend/sdk/displayprobe"
)

const (
	x11SocketDirectory               = "/tmp/.X11-unix"
	hostDisplayCapabilityNative      = "runtime.display.native"
	hostDisplayCapabilityHostX11     = "runtime.display.host-x11"
	hostDisplayCapabilityHostWayland = "runtime.display.host-wayland"
	hostDisplayCapabilityContainer   = "runtime.display.container"
)

func probeHostRuntimeDisplay() HostRuntimeDisplay {
	return probeHostRuntimeDisplayContext(context.Background())
}

func probeHostRuntimeDisplayContext(ctx context.Context) HostRuntimeDisplay {
	observation := displayprobe.New(displayprobe.Config{LookPath: hostLoadLookPath}).Observe()
	probe := HostRuntimeDisplay{
		Platform:      observation.Platform,
		Containerized: observation.Containerized,
		Native:        observation.Native,
		Capabilities:  uniqueSortedStrings(observation.Capabilities),
		X11:           HostRuntimeDisplayX11{Available: observation.X11.Available, Reason: observation.X11.Reason},
		Wayland:       HostRuntimeDisplayWayland{Available: observation.Wayland.Available, Reason: observation.Wayland.Reason},
		Reason:        observation.Reason,
	}
	probe.Recording = probeDisplayRecordingCapability(ctx, time.Now().UTC())
	if probe.Recording.Status == DisplayRecordingReady {
		probe.Capabilities = append(probe.Capabilities, "display.recording")
	}
	return probe
}

// displayRuntimeOrganizers projects an interactive host display into the
// software graph. It is an observed
// capability provider, not a scheduled Item or a Load: Xallet's native
// display adapter uses it only after the host has reported that an interactive
// display is available.
func displayRuntimeOrganizers(probe HostRuntimeDisplay, observedAt time.Time) []HostRuntimePackage {
	if !probe.Native {
		return nil
	}
	capabilities := append([]string{}, probe.Capabilities...)
	capabilities = append(capabilities, "display.surface.native", "display.capture", "display.input")
	if probe.Recording.Status == DisplayRecordingReady {
		capabilities = append(capabilities, "display.recording")
	}
	return []HostRuntimePackage{{
		Schema:       "xallet.runtime.package.v1",
		ID:           "package:organizer/display-native",
		Name:         "Native Display Manager",
		Roles:        []PackageRole{PackageRoleOrganizer},
		SourceKind:   "display",
		Capabilities: uniqueSortedStrings(capabilities),
		Ownership:    "observed",
		Status:       "available",
		ObservedAt:   observedAt,
	}}
}

func probeHostNativeDisplay() (bool, string) {
	probe := displayprobe.New(displayprobe.Config{LookPath: hostLoadLookPath}).Observe()
	return probe.Native, probe.Reason
}

func probeHostDarwinDisplay() (bool, string) {
	return probeHostNativeDisplay()
}

func probeHostWindowsDisplay() (bool, string) {
	return probeHostNativeDisplay()
}

func probeHostX11Display() HostRuntimeDisplayX11 {
	value := displayprobe.New(displayprobe.Config{LookPath: hostLoadLookPath}).Observe().X11
	return HostRuntimeDisplayX11{Available: value.Available, Reason: value.Reason}
}

func probeHostWaylandDisplay() HostRuntimeDisplayWayland {
	value := displayprobe.New(displayprobe.Config{LookPath: hostLoadLookPath}).Observe().Wayland
	return HostRuntimeDisplayWayland{Available: value.Available, Reason: value.Reason}
}

func resolveX11Socket(display string) (string, error) {
	return displayprobe.ResolveX11Socket(display)
}

func isContainerizedRuntime() bool {
	return displayprobe.New(displayprobe.Config{LookPath: hostLoadLookPath}).Observe().Containerized
}
