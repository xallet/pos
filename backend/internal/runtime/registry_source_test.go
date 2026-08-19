package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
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

func TestFilesystemRegistrySourceLoadsPluginManifests(t *testing.T) {
	root := t.TempDir()
	services := filepath.Join(root, "infra", "registry", "services")
	plugins := filepath.Join(root, "infra", "registry", "plugins")
	if err := os.MkdirAll(services, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(services, "test-service.xallet.yaml"), []byte("id: test-service\nname: Test Service\nrunners:\n  local:\n    driver: process\n    binary: echo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plugin := []byte("id: xallet.io/test\nname: Test Plugin\nversion: 0.1.0\nprotocol: xallet.plugin.v1\nkinds: [virtualizer]\ncapabilities: [apply, remove]\nexecutable: bin/test-plugin\n")
	if err := os.WriteFile(filepath.Join(plugins, "test.xallet.yaml"), plugin, 0o644); err != nil {
		t.Fatal(err)
	}

	catalog, err := NewCatalogFromSource(context.Background(), FilesystemRegistrySource{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.PluginEntries()) != 1 || catalog.PluginEntries()[0].ID != "xallet.io/test" {
		t.Fatalf("unexpected plugin entries: %+v", catalog.PluginEntries())
	}
}

func TestCatalogResolvesPluginVersionAndKind(t *testing.T) {
	catalog, err := NewCatalogFromSource(context.Background(), BundleRegistrySource{
		Entries: []RegistryManifest{testRegistryManifest("plugin-service")},
		Plugins: []PluginManifest{
			{ID: "xallet.io/test", Version: "0.1.0", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindVirtualizer}, Capabilities: []string{"apply"}},
			{ID: "xallet.io/test", Version: "0.1.1", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindVirtualizer}, Capabilities: []string{"apply", "remove"}},
			{ID: "xallet.io/test", Version: "0.2.0", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindVirtualizer}, Capabilities: []string{"apply", "remove"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := catalog.ResolvePlugin(PluginReference{Source: "xallet.io/test", Version: "^0.1.0"}, PocketItemVirtualizer)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Version != "0.1.1" {
		t.Fatalf("expected newest compatible plugin, got %+v", resolved)
	}
}

func TestCatalogResolvesOrganizerPlugin(t *testing.T) {
	catalog, err := NewCatalogFromSource(context.Background(), BundleRegistrySource{
		Entries: []RegistryManifest{testRegistryManifest("organizer-service")},
		Plugins: []PluginManifest{
			{ID: "xallet.io/terraform", Version: "0.1.0", Protocol: pluginprotocol.Version, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer}, Capabilities: []string{"plan", "apply"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := catalog.ResolveOrganizer(PluginReference{Source: "xallet.io/terraform", Version: "^0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ID != "xallet.io/terraform" {
		t.Fatalf("unexpected organizer plugin: %+v", resolved)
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
	server := &Server{catalog: catalog, interfacePlugins: []InterfacePlugin{NewLegacyAPIPlugin()}}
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
