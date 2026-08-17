package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	x11SocketDirectory               = "/tmp/.X11-unix"
	hostDisplayCapabilityNative      = "runtime.display.native"
	hostDisplayCapabilityHostX11     = "runtime.display.host-x11"
	hostDisplayCapabilityHostWayland = "runtime.display.host-wayland"
	hostDisplayCapabilityContainer   = "runtime.display.container"
	hostDisplayProbeUnsupported      = "host-native display probing is not available on this platform"
)

func probeHostRuntimeDisplay() HostRuntimeDisplay {
	probe := HostRuntimeDisplay{
		Platform:      runtime.GOOS,
		Containerized: isContainerizedRuntime(),
	}
	probe.Recording = probeDisplayRecordingCapability(context.Background(), time.Now().UTC())
	probe.X11 = probeHostX11Display()
	probe.Wayland = probeHostWaylandDisplay()
	if probe.Platform == "linux" {
		probe.Native = probe.X11.Available || probe.Wayland.Available
	} else {
		probe.Native, probe.Reason = probeHostNativeDisplay()
	}

	if probe.X11.Available {
		probe.Capabilities = append(probe.Capabilities, hostDisplayCapabilityHostX11)
	}
	if probe.Wayland.Available {
		probe.Capabilities = append(probe.Capabilities, hostDisplayCapabilityHostWayland)
	}
	if probe.Native {
		probe.Capabilities = append(probe.Capabilities, hostDisplayCapabilityNative)
	}
	if probe.Containerized {
		probe.Capabilities = append(probe.Capabilities, hostDisplayCapabilityContainer)
	}
	if probe.Recording.Status == DisplayRecordingReady {
		probe.Capabilities = append(probe.Capabilities, "display.recording")
	}
	if !probe.Native && probe.Reason == "" {
		if probe.X11.Reason != "" {
			probe.Reason = probe.X11.Reason
		} else if probe.Wayland.Reason != "" {
			probe.Reason = probe.Wayland.Reason
		}
	}
	return probe
}

// displayRuntimeManagers projects an interactive host display into the same
// manager inventory as package and runtime managers. It is an observed
// capability provider, not a scheduled Item or a Load: Xallet's native
// display adapter uses it only after the host has reported that an interactive
// display is available.
func displayRuntimeManagers(probe HostRuntimeDisplay, observedAt time.Time) []HostRuntimeManager {
	if !probe.Native {
		return nil
	}
	capabilities := append([]string{}, probe.Capabilities...)
	capabilities = append(capabilities, "display.surface.native", "display.capture", "display.input")
	if probe.Recording.Status == DisplayRecordingReady {
		capabilities = append(capabilities, "display.recording")
	}
	return []HostRuntimeManager{{
		Schema:       "xallet.runtime.manager.v1",
		ID:           "manager:display-native",
		Name:         "Native Display Manager",
		ManagerType:  "display",
		Capabilities: uniqueSortedStrings(capabilities),
		Ownership:    "observed",
		ObservedAt:   observedAt,
	}}
}

func probeHostNativeDisplay() (bool, string) {
	switch runtime.GOOS {
	case "darwin":
		return probeHostDarwinDisplay()
	case "windows":
		return probeHostWindowsDisplay()
	default:
		return false, hostDisplayProbeUnsupported
	}
}

func probeHostDarwinDisplay() (bool, string) {
	if strings.TrimSpace(os.Getenv("CI")) != "" {
		return false, "macOS CI environment is not expected to expose an interactive desktop"
	}

	if strings.TrimSpace(os.Getenv("SSH_CONNECTION")) != "" || strings.TrimSpace(os.Getenv("SSH_CLIENT")) != "" || strings.TrimSpace(os.Getenv("SSH_TTY")) != "" {
		if strings.TrimSpace(os.Getenv("DISPLAY")) == "" {
			return false, "SSH session does not expose a local macOS display"
		}
	}

	return true, ""
}

func probeHostWindowsDisplay() (bool, string) {
	session := strings.TrimSpace(os.Getenv("SESSIONNAME"))
	if session == "" {
		return false, "WINDOWS SESSIONNAME is not set"
	}
	if strings.EqualFold(session, "Services") {
		return false, "Windows session is running under service context"
	}
	return true, ""
}

func probeHostX11Display() HostRuntimeDisplayX11 {
	result := HostRuntimeDisplayX11{}
	display := strings.TrimSpace(os.Getenv("DISPLAY"))
	if display == "" {
		result.Reason = "DISPLAY environment variable is not set"
		return result
	}

	socket, err := resolveX11Socket(display)
	if err != nil {
		result.Display = display
		result.Reason = err.Error()
		return result
	}

	if _, err := os.Stat(socket); err != nil {
		result.Display = display
		result.Socket = socket
		result.Reason = "X11 socket was not found at " + socket
		return result
	}

	result.Available = true
	result.Display = display
	result.Socket = socket
	return result
}

func probeHostWaylandDisplay() HostRuntimeDisplayWayland {
	result := HostRuntimeDisplayWayland{}
	display := strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY"))
	if display == "" {
		result.Reason = "WAYLAND_DISPLAY environment variable is not set"
		return result
	}
	runtimeDir := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR"))
	if runtimeDir == "" {
		result.Reason = "XDG_RUNTIME_DIR environment variable is not set"
		return result
	}
	socket := filepath.Join(runtimeDir, display)
	if _, err := os.Stat(socket); err != nil {
		result.Display = display
		result.RuntimeDirectory = runtimeDir
		result.Socket = socket
		result.Reason = "Wayland socket was not found at " + socket
		return result
	}
	result.Available = true
	result.Display = display
	result.RuntimeDirectory = runtimeDir
	result.Socket = socket
	return result
}

func resolveX11Socket(display string) (string, error) {
	display = strings.TrimSpace(display)
	if display == "" {
		return "", fmt.Errorf("DISPLAY value is empty")
	}

	host, remainder, found := strings.Cut(display, ":")
	if !found {
		return "", fmt.Errorf("DISPLAY value %q has no display number", display)
	}
	if host != "" {
		host = strings.TrimSpace(host)
		if host != "localhost" && host != "unix" {
			return "", fmt.Errorf("DISPLAY value %q points to a non-local display host", display)
		}
	}

	remainder = strings.TrimSpace(remainder)
	if strings.Contains(remainder, ".") {
		remainder = strings.SplitN(remainder, ".", 2)[0]
	}
	if remainder == "" {
		remainder = "0"
	}
	server, err := strconv.Atoi(remainder)
	if err != nil {
		return "", fmt.Errorf("DISPLAY value %q server number is invalid", display)
	}

	return filepath.Join(x11SocketDirectory, "X"+strconv.Itoa(server)), nil
}

func isContainerizedRuntime() bool {
	if value := strings.TrimSpace(os.Getenv("container")); value != "" {
		return true
	}
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	if data, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		content := strings.ToLower(string(data))
		return strings.Contains(content, "/docker/") ||
			strings.Contains(content, "/containerd/") ||
			strings.Contains(content, "/podman/") ||
			strings.Contains(content, "/kubepods/")
	}
	return false
}
