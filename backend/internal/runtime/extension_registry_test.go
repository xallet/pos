package runtime

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	extension "github.com/akive/xallet/backend/protocol/extension"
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

func TestProcessExtensionDownloadsOnlyVerifiedHostArtifact(t *testing.T) {
	payload := []byte("#!/bin/sh\nexit 0\n")
	digest := sha256.Sum256(payload)
	remote := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		_, _ = writer.Write(payload)
	}))
	defer remote.Close()
	manifest := ExtensionManifest{
		APIVersion: extension.Version, Kind: "PlatformExtension", ID: "example.io/downloaded-api", Version: "1.0.0",
		Modes:         []extension.Mode{extension.ModeProcessIPC},
		Contributions: []extension.Contribution{{ID: "http-routes", Point: extension.PointAPIInterface, ContractVersion: extension.Version, HostOperations: []string{"interface.http"}}},
		Artifacts:     []ExtensionArtifact{{OS: goruntime.GOOS, Arch: goruntime.GOARCH, URL: remote.URL, SHA256: fmt.Sprintf("%x", digest), Executable: "example-api"}},
	}
	if err := validateExtensionManifest(manifest); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store := NewStore(HostDesktop, NewCatalog(nil))
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(root, HostDesktop, store, nil))
	path, err := server.extensionExecutable(context.Background(), manifest)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(payload) {
		t.Fatalf("cached extension = %q, %v", got, err)
	}
	if err := os.MkdirAll(filepath.Join(root, "dist", "packages"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dist", "packages", "example-api"), []byte("unexpected"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := server.extensionExecutable(context.Background(), manifest); err == nil {
		t.Fatal("local extension artifact checksum mismatch was accepted")
	}
	manifest.Artifacts[0].SHA256 = strings.Repeat("a", 64)
	if _, err := server.extensionExecutable(context.Background(), manifest); err == nil {
		t.Fatal("extension artifact checksum mismatch was accepted")
	}
}
