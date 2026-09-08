package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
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
