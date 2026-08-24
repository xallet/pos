package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestResolveX11Socket(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		display   string
		want      string
		wantError bool
	}{
		{name: "local default", display: ":0", want: filepath.Join(x11SocketDirectory, "X0")},
		{name: "local with screen", display: ":0.0", want: filepath.Join(x11SocketDirectory, "X0")},
		{name: "remote host local alias", display: "localhost:2.0", want: filepath.Join(x11SocketDirectory, "X2")},
		{name: "unix alias", display: "unix:3", want: filepath.Join(x11SocketDirectory, "X3")},
		{name: "invalid display", display: "foo", wantError: true},
		{name: "non-local host", display: "otherhost:0", wantError: true},
	}

	for _, testCase := range tests {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			socket, err := resolveX11Socket(testCase.display)
			if testCase.wantError {
				if err == nil {
					t.Fatalf("expected error for display %q", testCase.display)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if socket != testCase.want {
				t.Fatalf("expected socket %q, got %q", testCase.want, socket)
			}
		})
	}
}

func TestProbeHostRuntimeDisplayLinuxPaths(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only test for host display probing")
	}

	t.Cleanup(func() {
		_ = os.Remove(filepath.Join(x11SocketDirectory, "X42"))
		_ = os.Remove(filepath.Join(x11SocketDirectory, "xallet-wayland-0"))
	})

	if err := os.MkdirAll(x11SocketDirectory, 0o755); err != nil {
		t.Fatalf("prepare x11 socket directory: %v", err)
	}
	x11Socket := filepath.Join(x11SocketDirectory, "X42")
	if err := os.WriteFile(x11Socket, []byte{}, 0o644); err != nil {
		t.Fatalf("write temporary x11 socket: %v", err)
	}

	runtimeDir := t.TempDir()
	waylandSocket := filepath.Join(runtimeDir, "xallet-wayland-0")
	if err := os.WriteFile(waylandSocket, []byte{}, 0o644); err != nil {
		t.Fatalf("write temporary wayland socket: %v", err)
	}

	t.Setenv("DISPLAY", ":42")
	t.Setenv("WAYLAND_DISPLAY", "xallet-wayland-0")
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)

	probe := probeHostRuntimeDisplay()
	if probe.Platform != "linux" {
		t.Fatalf("expected linux platform")
	}
	if !probe.Native {
		t.Fatal("expected native display probe to be available")
	}
	if !containsString(probe.Capabilities, hostDisplayCapabilityNative) ||
		!containsString(probe.Capabilities, hostDisplayCapabilityHostX11) ||
		!containsString(probe.Capabilities, hostDisplayCapabilityHostWayland) {
		t.Fatalf("unexpected capabilities: %#v", probe.Capabilities)
	}
	if !probe.X11.Available || !probe.Wayland.Available {
		t.Fatalf("expected both backends to be available: %#v", probe)
	}
	payload, err := json.Marshal(probe)
	if err != nil {
		t.Fatal(err)
	}
	for _, privateValue := range []string{x11Socket, waylandSocket, runtimeDir, ":42", "xallet-wayland-0"} {
		if strings.Contains(string(payload), privateValue) {
			t.Fatalf("Computer display observation leaked %q: %s", privateValue, payload)
		}
	}
}

func TestDisplayRuntimeOrganizersExposeNativeDisplayAsOrganizerPackage(t *testing.T) {
	observedAt := time.Now().UTC()
	packages := displayRuntimeOrganizers(HostRuntimeDisplay{
		Native:       true,
		Capabilities: []string{hostDisplayCapabilityNative},
		Recording:    DisplayRecordingCapability{Status: DisplayRecordingReady},
	}, observedAt)
	if len(packages) != 1 || packages[0].ID != "package:organizer/display-native" || !packageHasRole(packages[0], PackageRoleOrganizer) {
		t.Fatalf("native display Organizer Package = %#v", packages)
	}
	if !containsString(packages[0].Capabilities, "display.surface.native") ||
		!containsString(packages[0].Capabilities, "display.recording") {
		t.Fatalf("native display Organizer Package capabilities = %#v", packages[0].Capabilities)
	}
}

func TestProbeHostRuntimeDisplayWithoutDisplayStillSupportsWayland(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only test for host display probing")
	}

	runtimeDir := t.TempDir()
	waylandSocket := filepath.Join(runtimeDir, "xallet-wayland-0")
	if err := os.WriteFile(waylandSocket, []byte{}, 0o644); err != nil {
		t.Fatalf("write temporary wayland socket: %v", err)
	}

	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "xallet-wayland-0")
	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)

	probe := probeHostRuntimeDisplay()
	if !probe.Wayland.Available || !probe.Native {
		t.Fatalf("expected wayland native availability: %#v", probe)
	}
	if !containsString(probe.Capabilities, hostDisplayCapabilityHostWayland) {
		t.Fatalf("missing wayland capability: %#v", probe.Capabilities)
	}
	if probe.Reason != "" {
		t.Fatalf("unexpected probe reason: %q", probe.Reason)
	}
}

func TestProbeHostRuntimeDisplayMissingDisplay(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux-only test for host display probing")
	}
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("XDG_RUNTIME_DIR", "")

	probe := probeHostRuntimeDisplay()
	if probe.Native {
		t.Fatalf("expected no native display probe")
	}
	if probe.Reason != "DISPLAY environment variable is not set" {
		t.Fatalf("unexpected reason: %q", probe.Reason)
	}
}
