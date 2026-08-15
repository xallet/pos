package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFilesystemRegistrySourceLoadsDevelopmentManifests(t *testing.T) {
	root := t.TempDir()
	services := filepath.Join(root, "infra", "registry", "services")
	if err := os.MkdirAll(services, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`
id: test-service
name: Test Service
runners:
  local:
    driver: process
    binary: echo
    args: [ok]
`)
	if err := os.WriteFile(filepath.Join(services, "test-service.xallet.yaml"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}

	catalog, err := NewCatalogFromSource(context.Background(), FilesystemRegistrySource{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if catalog.RegistrySource() == "" || len(catalog.RegistryEntries()) != 1 {
		t.Fatalf("unexpected filesystem catalog metadata: source=%q entries=%d", catalog.RegistrySource(), len(catalog.RegistryEntries()))
	}
	if _, ok := catalog.GetByServiceID("test-service"); !ok {
		t.Fatal("expected service in catalog")
	}
}

func TestBundleRegistrySourceLoadsEmbeddedEntries(t *testing.T) {
	entry := testRegistryManifest("embedded-service")
	catalog, err := NewCatalogFromSource(context.Background(), BundleRegistrySource{Entries: []RegistryManifest{entry}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.GetByServiceID("embedded-service"); !ok {
		t.Fatal("expected embedded service in catalog")
	}
}

func TestBundleRegistrySourceLoadsBundleFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.bundle.json")
	payload, err := json.Marshal(RegistryBundle{
		Schema:   "xallet.registry.bundle.v1",
		Services: []RegistryManifest{testRegistryManifest("bundle-file-service")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	catalog, err := NewCatalogFromSource(context.Background(), BundleRegistrySource{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.GetByServiceID("bundle-file-service"); !ok {
		t.Fatal("expected bundle-file service in catalog")
	}
}

func TestRemoteRegistrySourceLoadsBundle(t *testing.T) {
	entry := testRegistryManifest("remote-service")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(RegistryBundle{
			Schema:   "xallet.registry.bundle.v1",
			Source:   "test",
			Services: []RegistryManifest{entry},
		})
	}))
	defer server.Close()

	catalog, err := NewCatalogFromSource(context.Background(), RemoteRegistrySource{URL: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := catalog.GetByServiceID("remote-service"); !ok {
		t.Fatal("expected remote service in catalog")
	}
}

func TestNewRegistrySourceFromEnvDefaultsToFilesystem(t *testing.T) {
	t.Setenv("XALLET_REGISTRY_SOURCE", "")
	t.Setenv("XALLET_REGISTRY_ROOT", "")
	t.Setenv("XALLET_REGISTRY_URL", "")
	t.Setenv("XALLET_REGISTRY_BUNDLE", "")

	source, err := NewRegistrySourceFromEnv("/workspace")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := source.(FilesystemRegistrySource); !ok {
		t.Fatalf("expected filesystem source, got %T", source)
	}
}

func TestRegistryServicesEndpointReturnsResolvedBundle(t *testing.T) {
	catalog, err := NewCatalogFromSource(context.Background(), BundleRegistrySource{
		Entries: []RegistryManifest{testRegistryManifest("api-service")},
	})
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{catalog: catalog}
	recording := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/registry/services", nil)
	server.Routes().ServeHTTP(recording, request)
	if recording.Code != http.StatusOK {
		t.Fatalf("expected registry endpoint status 200, got %d", recording.Code)
	}
	var bundle RegistryBundle
	if err := json.NewDecoder(recording.Body).Decode(&bundle); err != nil {
		t.Fatal(err)
	}
	if bundle.Schema != "xallet.registry.bundle.v1" || len(bundle.Services) != 1 {
		t.Fatalf("unexpected registry response: %#v", bundle)
	}
}

func testRegistryManifest(id string) RegistryManifest {
	return RegistryManifest{
		ID:   id,
		Name: id,
		Runners: map[string]RegistryRunner{
			"local": {Driver: string(DriverProcess), Binary: "echo"},
		},
	}
}
