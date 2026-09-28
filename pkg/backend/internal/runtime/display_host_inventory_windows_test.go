//go:build windows
// +build windows

package runtime

import (
	"strings"
	"testing"
)

func TestProbeHostRuntimeDisplayWindowsNoSession(t *testing.T) {
	t.Setenv("SESSIONNAME", "")
	t.Setenv("CI", "")

	probe := probeHostRuntimeDisplay()
	if probe.Native {
		t.Fatal("expected native display to be unavailable when SESSIONNAME is missing")
	}
	if !strings.Contains(probe.Reason, "SESSIONNAME") {
		t.Fatalf("unexpected probe reason: %q", probe.Reason)
	}
}

func TestProbeHostRuntimeDisplayWindowsServiceContext(t *testing.T) {
	t.Setenv("SESSIONNAME", "Services")

	probe := probeHostRuntimeDisplay()
	if probe.Native {
		t.Fatal("expected native display to be unavailable for service session")
	}
	if !strings.Contains(probe.Reason, "service") {
		t.Fatalf("unexpected probe reason: %q", probe.Reason)
	}
}

func TestProbeHostRuntimeDisplayWindowsInteractive(t *testing.T) {
	t.Setenv("SESSIONNAME", "Console")

	probe := probeHostRuntimeDisplay()
	if !probe.Native {
		t.Fatalf("expected native display to be available: %q", probe.Reason)
	}
	if len(probe.Capabilities) == 0 || !containsString(probe.Capabilities, hostDisplayCapabilityNative) {
		t.Fatalf("expected native display capability: %#v", probe.Capabilities)
	}
}
