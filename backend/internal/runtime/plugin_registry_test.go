package runtime

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestSelectedPackageWithoutArtifactReportsUnavailableLifecycle(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.activePluginManifests = map[string]PluginManifest{
		"xallet.io/unavailable": {
			ID: "xallet.io/unavailable", Version: "1.0.0", Protocol: pluginprotocol.Version,
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{"health"},
		},
	}
	states := supervisor.PluginLifecycleStates()
	if len(states) != 1 || states[0].PluginID != "xallet.io/unavailable" || states[0].Status != PluginStatusFailed || states[0].Health != "unavailable" {
		t.Fatalf("unavailable selected Package lifecycle = %+v", states)
	}
	state, err := supervisor.CheckPluginHealth(context.Background(), "xallet.io/unavailable")
	if err != nil || state.LastError != "Package artifact unavailable" {
		t.Fatalf("unavailable Package health = %+v, err=%v", state, err)
	}
}

func TestInstallPluginVerifiesLocalArtifactChecksum(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "plugin")
	payload := []byte("trusted package binary")
	if err := os.WriteFile(path, payload, 0o755); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(payload)
	manifest := PluginManifest{
		ID: "xallet.io/test-package", Version: "1.0.0", Protocol: pluginprotocol.Version,
		Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{"health"},
		Executable: path,
		Artifacts:  []PluginArtifact{{OS: runtime.GOOS, Arch: runtime.GOARCH, SHA256: fmt.Sprintf("%x", digest)}},
	}
	resolved, err := installPlugin(t.Context(), root, manifest)
	if err != nil {
		t.Fatalf("installPlugin: %v", err)
	}
	if resolved != path {
		t.Fatalf("resolved executable = %q, want %q", resolved, path)
	}
}

func TestInstallPluginRejectsChangedLocalArtifact(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "plugin")
	if err := os.WriteFile(path, []byte("changed package binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := PluginManifest{
		ID: "xallet.io/test-package", Version: "1.0.0", Protocol: pluginprotocol.Version,
		Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{"health"},
		Executable: path,
		Artifacts:  []PluginArtifact{{OS: runtime.GOOS, Arch: runtime.GOARCH, SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
	}
	if _, err := installPlugin(t.Context(), root, manifest); err == nil {
		t.Fatal("expected changed local artifact to be rejected")
	}
}

func TestVerifyPluginBytesRejectsMalformedChecksum(t *testing.T) {
	for _, checksum := range []string{"short", "gggggggggggggggggggggggggggggggggggggggggggggggggggggggggggggggg"} {
		if err := verifyPluginBytes([]byte("payload"), checksum); err == nil {
			t.Fatalf("checksum %q was accepted", checksum)
		}
	}
}

func TestVerifyPluginBytesOptionalChecksum(t *testing.T) {
	for _, checksum := range []string{"", "  "} {
		if err := verifyPluginBytes([]byte("development artifact"), checksum); err != nil {
			t.Fatalf("omitted checksum rejected: %v", err)
		}
	}
}

func TestPluginManifestRejectsMalformedArtifactChecksum(t *testing.T) {
	_, err := parsePluginManifest([]byte(`id: xallet.io/test-package
version: 1.0.0
protocol: xallet.plugin.v1
roles: [organizer]
kinds: [organizer]
capabilities: [health]
artifacts:
  - os: darwin
    arch: arm64
    sha256: not-a-digest
`), "test-plugin")
	if err == nil {
		t.Fatal("expected malformed artifact checksum to be rejected")
	}
}
