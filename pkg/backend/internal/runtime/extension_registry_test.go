package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	extension "github.com/xallet/xallet/protocol/extension"
)

func TestFilesystemRegistrySourceLoadsPlatformExtensionsSeparately(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "infra", "registry", "extensions")
	services := filepath.Join(root, "infra", "registry", "services")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(services, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(services, "placeholder.xallet.yaml"), []byte("id: placeholder\nname: Placeholder\nrunners:\n  local:\n    driver: process\n    implementation: xallet.io/process-runner\n    binary: echo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := `apiVersion: xallet.extension.v1
kind: PlatformExtension
id: example.extension
version: 1.0.0
modes: [compiled-in]
contributions:
  - id: api
    point: api-interface
    contractVersion: xallet.extension.v1
configSchema:
  type: object
  additionalProperties: false
`
	if err := os.WriteFile(filepath.Join(directory, "example.xallet.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := NewCatalogFromSource(context.Background(), FilesystemRegistrySource{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.ExtensionEntries()) != 1 || len(catalog.PluginEntries()) != 0 {
		t.Fatalf("extension was conflated with Package registry: %+v", catalog.ExtensionEntries())
	}
}

func TestExtensionConfigSchemaIsStrictAndTyped(t *testing.T) {
	manifest := ExtensionManifest{
		APIVersion: extension.Version,
		Kind:       "PlatformExtension",
		ID:         "example.config",
		Version:    "1.0.0",
		Modes:      []extension.Mode{extension.ModeCompiledIn},
		Contributions: []extension.Contribution{{
			ID: "api", Point: extension.PointAPIInterface, ContractVersion: extension.Version,
		}},
		ConfigSchema: json.RawMessage(`{
            "type":"object",
            "properties":{
                "name":{"type":"string"},
                "enabled":{"type":"boolean"},
                "retries":{"type":"integer"},
                "ratio":{"type":"number"}
            },
            "required":["name"],
            "additionalProperties":false
        }`),
	}
	if err := validateExtensionManifest(manifest); err != nil {
		t.Fatal(err)
	}
	if err := validateExtensionConfig(manifest, json.RawMessage(`{"name":"x","enabled":true,"retries":2,"ratio":1.5}`)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []json.RawMessage{
		json.RawMessage(`{}`),
		json.RawMessage(`{"name":3}`),
		json.RawMessage(`{"name":"x","enabled":"true"}`),
		json.RawMessage(`{"name":"x","retries":2.5}`),
		json.RawMessage(`{"name":"x","unknown":true}`),
		json.RawMessage(`null`),
	} {
		if err := validateExtensionConfig(manifest, raw); err == nil {
			t.Fatalf("invalid config %s was accepted", raw)
		}
	}
}

func TestExtensionConfigSchemaRejectsUnsupportedKeywords(t *testing.T) {
	manifest := ExtensionManifest{
		APIVersion: extension.Version,
		Kind:       "PlatformExtension",
		ID:         "example.config-schema",
		Version:    "1.0.0",
		Modes:      []extension.Mode{extension.ModeCompiledIn},
		Contributions: []extension.Contribution{{
			ID: "api", Point: extension.PointAPIInterface, ContractVersion: extension.Version,
		}},
		ConfigSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string","minLength":1}},"additionalProperties":false}`),
	}
	if err := validateExtensionManifest(manifest); err == nil {
		t.Fatal("unsupported config schema keyword was accepted")
	}
	manifest.ConfigSchema = json.RawMessage(`{"type":"object","additionalProperties":true}`)
	if err := validateExtensionManifest(manifest); err == nil {
		t.Fatal("open config schema was accepted")
	}
}
