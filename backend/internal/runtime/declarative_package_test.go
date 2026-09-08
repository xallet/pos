package runtime

import (
	"encoding/json"
	"testing"

	shellprobeorganizer "github.com/akive/xallet/backend/components/organizers/shell-probe"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestDeclarativePackageManifestUsesSharedDriverConfiguration(t *testing.T) {
	manifest, err := parsePluginManifest([]byte(`
id: xallet.io/node-builder
name: Xallet Node Builder
version: 0.1.0
protocol: xallet.plugin.v1
roles:
  - builder
kinds:
  - package
capabilities:
  - observe
driver: xallet.io/toolchain-observer
config:
  candidates:
    - id: node
      name: Node.js
      kind: interpreter
      commands:
        - node
      versionArgs:
        - --version
      capabilities:
        - runtime.node
  provides:
    - builder.observe.node
transport: ipc
executable: dist/packages/xallet-package-toolchain-observer
`), "node-builder.xallet.yaml")
	if err != nil {
		t.Fatalf("parse declarative Package manifest: %v", err)
	}
	if manifest.Driver != "xallet.io/toolchain-observer" {
		t.Fatalf("unexpected driver: %q", manifest.Driver)
	}
	var config struct {
		Candidates []builderprotocol.Candidate `json:"candidates"`
		Provides   []string                    `json:"provides"`
	}
	if err := json.Unmarshal(manifest.Config, &config); err != nil {
		t.Fatalf("decode driver config: %v", err)
	}
	if len(config.Candidates) != 1 || config.Candidates[0].ID != "node" {
		t.Fatalf("unexpected candidates: %#v", config.Candidates)
	}
	if len(config.Provides) != 1 || config.Provides[0] != "builder.observe.node" {
		t.Fatalf("unexpected provides: %#v", config.Provides)
	}
}

func TestDeclarativePackagesMayShareOneDriver(t *testing.T) {
	base := PluginManifest{
		Version: "0.1.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleBuilder},
		Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Capabilities: []string{"observe"},
		Driver: "xallet.io/toolchain-observer", Config: json.RawMessage(`{"candidates":[]}`),
		Executable: "dist/packages/xallet-package-toolchain-observer",
	}
	for _, id := range []string{"xallet.io/node-builder", "xallet.io/python-builder"} {
		manifest := base
		manifest.ID = id
		if err := validatePluginManifest(manifest); err != nil {
			t.Fatalf("validate shared-driver manifest %s: %v", id, err)
		}
	}
}

func TestDeclarativeConfigRequiresDriver(t *testing.T) {
	manifest := PluginManifest{
		ID: "xallet.io/invalid", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleBuilder}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage},
		Capabilities: []string{"observe"}, Config: json.RawMessage(`{"value":true}`),
	}
	if err := validatePluginManifest(manifest); err == nil {
		t.Fatal("expected config without driver to be rejected")
	}
}

func TestShellOrganizerManifestUsesReusableDriverConfig(t *testing.T) {
	manifest, err := parsePluginManifest([]byte(`
id: xallet.io/shell-organizer
version: 0.1.0
protocol: xallet.plugin.v1
roles: [organizer]
kinds: [organizer]
capabilities: [observe]
driver: xallet.io/shell-probe
config:
  maxArgs: 64
executable: dist/packages/xallet-package-shell-probe
`), "shell-organizer.xallet.yaml")
	if err != nil {
		t.Fatalf("parse Shell Organizer manifest: %v", err)
	}
	if manifest.Driver != "xallet.io/shell-probe" {
		t.Fatalf("unexpected Shell driver: %q", manifest.Driver)
	}
	var config shellprobeorganizer.ManifestConfig
	if err := pluginprotocol.DecodeConfig(manifest.Config, &config); err != nil {
		t.Fatalf("decode Shell driver config: %v", err)
	}
	if err := config.Validate(); err != nil || config.MaxArgs != 64 {
		t.Fatalf("unexpected Shell driver config: %+v err=%v", config, err)
	}
}
