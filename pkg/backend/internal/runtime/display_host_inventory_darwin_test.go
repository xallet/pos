//go:build darwin
// +build darwin

package runtime

import (
	"strings"
	"testing"
)

func TestProbeHostRuntimeDisplayDarwinHeadlessOverSSH(t *testing.T) {
	t.Setenv("SSH_CONNECTION", "1")
	t.Setenv("DISPLAY", "")
	t.Setenv("CI", "")

	probe := probeHostRuntimeDisplay()
	if probe.Native {
		t.Fatal("expected native display to be unavailable for SSH session without DISPLAY")
	}
	if !strings.Contains(probe.Reason, "SSH session") {
		t.Fatalf("unexpected probe reason: %q", probe.Reason)
	}
}

func TestProbeHostRuntimeDisplayDarwinCI(t *testing.T) {
	t.Setenv("CI", "true")
	t.Setenv("DISPLAY", ":0")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_CLIENT", "")
	t.Setenv("SSH_TTY", "")

	probe := probeHostRuntimeDisplay()
	if probe.Native {
		t.Fatal("expected native display to be unavailable in CI")
	}
	if !strings.Contains(probe.Reason, "CI") {
		t.Fatalf("unexpected probe reason: %q", probe.Reason)
	}
}

func TestProbeHostRuntimeDisplayDarwinInteractive(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("SSH_CONNECTION", "")
	t.Setenv("SSH_CLIENT", "")
	t.Setenv("SSH_TTY", "")
	t.Setenv("DISPLAY", ":0")

	probe := probeHostRuntimeDisplay()
	if !probe.Native {
		t.Fatalf("expected native display to be available: %q", probe.Reason)
	}
	if len(probe.Capabilities) == 0 || !containsString(probe.Capabilities, hostDisplayCapabilityNative) {
		t.Fatalf("expected native display capability: %#v", probe.Capabilities)
	}
}
