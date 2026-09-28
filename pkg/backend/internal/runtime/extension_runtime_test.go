package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	extensionhost "github.com/xallet/xallet/extensions/host"
	extension "github.com/xallet/xallet/protocol/extension"
)

func testAPIExtensionManifest() ExtensionManifest {
	return ExtensionManifest{
		APIVersion: extension.Version, Kind: "PlatformExtension", ID: "xallet.io/api-v1", Version: "1.0.0",
		Platforms: []string{"darwin", "linux", "windows"}, Modes: []extension.Mode{extension.ModeCompiledIn},
		Contributions: []extension.Contribution{{ID: "http-routes", Point: extension.PointAPIInterface, ContractVersion: extension.Version, HostOperations: []string{"interface.http"}}},
	}
}

func TestExtensionGenerationRemainsActiveWhenCompositionPersistenceFails(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest()}
	store := NewStore(HostDesktop, catalog)
	prior, err := store.SetDesiredRuntimeComposition(RuntimeComposition{ID: "with-v1", Configured: true, Extensions: []extension.Selection{testAPIExtensionSelection()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	server.SetRuntimeComposition(prior, nil)
	if err := server.ApplyRuntimeExtensions(context.Background(), prior); err != nil {
		t.Fatal(err)
	}
	store.snapshot = failingCompositionSnapshot{err: errors.New("disk unavailable")}
	_, _, err = server.ApplyRuntimeComposition(context.Background(), RuntimeCompositionMutation{Composition: RuntimeComposition{ID: "without-v1"}, ExpectedRevision: uint64Pointer(prior.Revision)})
	if err == nil {
		t.Fatal("persistence failure accepted an extension change")
	}
	active := server.extensionHost.Active()
	if len(active) != 1 || active[0].Descriptor.ID != "xallet.io/api-v1" {
		t.Fatalf("prior extension generation was not retained: %+v", active)
	}
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("prior extension router was not retained: %d %s", recorder.Code, recorder.Body.String())
	}
}

func testAPIExtensionSelection() extension.Selection {
	return extension.Selection{ImplementationID: "xallet.io/api-v1", ContributionID: "http-routes", ContractVersion: extension.Version, Mode: extension.ModeCompiledIn, Required: true}
}

func TestCompiledInHTTPPlatformExtensionIsSelectedAndActive(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest()}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	composition := RuntimeComposition{ID: "with-v1", Configured: true, Extensions: []extension.Selection{testAPIExtensionSelection()}}
	server.SetRuntimeComposition(composition, nil)
	if err := server.ApplyRuntimeExtensions(context.Background(), composition); err != nil {
		t.Fatal(err)
	}
	active := server.extensionHost.Active()
	if len(active) != 1 || active[0].Descriptor.ID != "xallet.io/api-v1" || active[0].Generation == 0 {
		t.Fatalf("extension was not activated: %+v", active)
	}
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("compiled extension did not retain authenticated host route semantics: %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestApplyRuntimeCompositionPublishesExtensionAndRouterTogether(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest()}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	composition := RuntimeComposition{ID: "with-v1", Extensions: []extension.Selection{testAPIExtensionSelection()}}
	accepted, _, err := server.ApplyRuntimeComposition(context.Background(), RuntimeCompositionMutation{Composition: composition})
	if err != nil {
		t.Fatal(err)
	}
	if accepted.Revision == 0 || server.RuntimeComposition().Revision != accepted.Revision {
		t.Fatalf("runtime composition was not published: %+v", server.RuntimeComposition())
	}
	if persisted, found := store.DesiredRuntimeComposition(); !found || persisted.Revision != accepted.Revision || len(persisted.Extensions) != 1 {
		t.Fatalf("extension selection was not persisted: %+v", persisted)
	}
	if active := server.extensionHost.Active(); len(active) != 1 || !active[0].Ready {
		t.Fatalf("extension generation was not published: %+v", active)
	}
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("extension route was not published with composition: %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestPlatformExtensionHTTPRetainsHostAuthorization(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest()}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	if err := server.RequireAdminToken("test-token"); err != nil {
		t.Fatal(err)
	}
	composition := RuntimeComposition{ID: "with-v1", Extensions: []extension.Selection{testAPIExtensionSelection()}}
	server.SetRuntimeComposition(composition, nil)
	if err := server.ApplyRuntimeExtensions(context.Background(), composition); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{name: "missing token", want: http.StatusUnauthorized},
		{name: "host token", token: "test-token", want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil)
			if tc.token != "" {
				request.Header.Set("Authorization", "Bearer "+tc.token)
			}
			recorder := httptest.NewRecorder()
			server.Routes().ServeHTTP(recorder, request)
			if recorder.Code != tc.want {
				t.Fatalf("status %d, want %d: %s", recorder.Code, tc.want, recorder.Body.String())
			}
		})
	}
}

func TestExtensionSelectionRejectsUnavailableModesAndImplementations(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest()}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	selection := testAPIExtensionSelection()
	selection.Mode = extension.ModeProcessIPC
	if _, err := server.extensionRegistrations(RuntimeComposition{Extensions: []extension.Selection{selection}}); err == nil {
		t.Fatal("unimplemented process binding was admitted")
	}
	selection = testAPIExtensionSelection()
	selection.ImplementationID = "missing"
	if _, err := server.extensionRegistrations(RuntimeComposition{Extensions: []extension.Selection{selection}}); err == nil {
		t.Fatal("unknown extension was admitted")
	}
	selection = testAPIExtensionSelection()
	selection.Config = []byte(`{"unexpected":true}`)
	if _, err := server.extensionRegistrations(RuntimeComposition{Extensions: []extension.Selection{selection}}); err == nil {
		t.Fatal("undeclared extension configuration was admitted")
	}
	selection = testAPIExtensionSelection()
	selection.Required = false
	if _, err := server.extensionRegistrations(RuntimeComposition{Extensions: []extension.Selection{selection}}); err == nil {
		t.Fatal("optional extension selection was admitted without a lifecycle")
	}
	if err := validateRuntimeComposition(RuntimeComposition{ID: "optional", Extensions: []extension.Selection{selection}}); err == nil {
		t.Fatal("optional extension composition was accepted")
	}
}

func TestExtensionStatusProjectionDoesNotExposeConfiguration(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest()}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	composition := RuntimeComposition{ID: "with-v1", Configured: true, Extensions: []extension.Selection{testAPIExtensionSelection()}}
	composition.Extensions[0].Config = []byte(`{"secret":"must-not-escape"}`)
	server.SetRuntimeComposition(composition, nil)
	statuses := server.ExtensionStatuses()
	if len(statuses) != 1 || !statuses[0].Selected || strings.Contains(mustJSON(t, statuses), "must-not-escape") {
		t.Fatalf("unsafe extension status: %+v", statuses)
	}
}

func TestExtensionHTTPConflictsAreRejectedBeforeActivation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		manifests []ExtensionManifest
		plugins   []testHTTPInterfacePlugin
		selects   []extension.Selection
	}{
		{
			name:      "core route",
			manifests: []ExtensionManifest{testExtensionManifest("example.health", "routes", extension.PointAPIInterface, nil)},
			plugins:   []testHTTPInterfacePlugin{{id: "example-health", prefix: "/healthz", body: "unexpected"}},
			selects:   []extension.Selection{testExtensionSelection("example.health", "routes")},
		},
		{
			name:      "core interface namespace",
			manifests: []ExtensionManifest{testExtensionManifest("example.api", "routes", extension.PointAPIInterface, nil)},
			plugins:   []testHTTPInterfacePlugin{{id: "example-api", prefix: "/api/external", body: "unexpected"}},
			selects:   []extension.Selection{testExtensionSelection("example.api", "routes")},
		},
		{
			name:      "core public route outside descriptor namespace",
			manifests: []ExtensionManifest{testExtensionManifest("example.ingress", "routes", extension.PointAPIInterface, nil)},
			plugins:   []testHTTPInterfacePlugin{{id: "example-ingress", prefix: "/ingress", body: "unexpected"}},
			selects:   []extension.Selection{testExtensionSelection("example.ingress", "routes")},
		},
		{
			name: "selected extension namespace",
			manifests: []ExtensionManifest{
				testExtensionManifest("example.first", "routes", extension.PointAPIInterface, nil),
				testExtensionManifest("example.second", "routes", extension.PointAPIInterface, nil),
			},
			plugins: []testHTTPInterfacePlugin{
				{id: "example-first", prefix: "/example", body: "first"},
				{id: "example-second", prefix: "/example/child", body: "second"},
			},
			selects: []extension.Selection{
				testExtensionSelection("example.first", "routes"),
				testExtensionSelection("example.second", "routes"),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, factories := testExtensionServer(t, tc.manifests, tc.plugins)
			if err := server.ApplyRuntimeExtensions(context.Background(), RuntimeComposition{Extensions: tc.selects}); err == nil {
				t.Fatal("conflicting extension routes were accepted")
			}
			for _, factory := range factories {
				if factory.activations != 0 {
					t.Fatalf("route conflict initialized %s %d times", factory.descriptor.ID, factory.activations)
				}
			}
			if active := server.extensionHost.Active(); len(active) != 0 {
				t.Fatalf("route conflict published extensions: %+v", active)
			}
		})
	}
}

func TestExclusiveHostOperationsAreRejectedBeforeActivation(t *testing.T) {
	manifests := []ExtensionManifest{
		testExtensionManifest("example.first", "event", extension.PointEvent, []string{"host.shared"}),
		testExtensionManifest("example.second", "event", extension.PointEvent, []string{"host.shared"}),
	}
	server, factories := testExtensionServer(t, manifests, nil)
	composition := RuntimeComposition{Extensions: []extension.Selection{
		testExtensionSelection("example.first", "event"),
		testExtensionSelection("example.second", "event"),
	}}
	if err := server.ApplyRuntimeExtensions(context.Background(), composition); err == nil {
		t.Fatal("conflicting exclusive host operations were accepted")
	}
	for _, factory := range factories {
		if factory.activations != 0 {
			t.Fatalf("host operation conflict initialized %s", factory.descriptor.ID)
		}
	}
}

func TestHTTPContributionRequiresDeclaredHostOperation(t *testing.T) {
	manifest := testExtensionManifest("example.routes", "routes", extension.PointAPIInterface, nil)
	manifest.Contributions[0].HostOperations = nil
	server, factories := testExtensionServer(t, []ExtensionManifest{manifest}, []testHTTPInterfacePlugin{{id: "example-routes", prefix: "/example", body: "unexpected"}})
	if err := server.ApplyRuntimeExtensions(context.Background(), RuntimeComposition{Extensions: []extension.Selection{testExtensionSelection("example.routes", "routes")}}); err == nil {
		t.Fatal("HTTP contribution without interface.http host access was accepted")
	}
	if factories[manifest.ID].activations != 0 {
		t.Fatal("HTTP contribution without host access was initialized")
	}
}

func TestExtensionInterfaceRouterUsesPrevalidatedRoutes(t *testing.T) {
	manifest := testExtensionManifest("example.stable", "routes", extension.PointAPIInterface, nil)
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{manifest}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	calls := 0
	factory := &testExtensionFactory{descriptor: manifest.Descriptor(), plugin: changingHTTPInterfacePlugin{calls: &calls}}
	server.extensionFactoryResolver = func(ExtensionManifest, extension.Selection) (extensionhost.Factory, error) {
		return factory, nil
	}
	composition := RuntimeComposition{Extensions: []extension.Selection{testExtensionSelection(manifest.ID, "routes")}}
	if err := server.ApplyRuntimeExtensions(context.Background(), composition); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("HTTP routes were evaluated %d times, want one prevalidated plan", calls)
	}
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/stable/status", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "first" {
		t.Fatalf("prevalidated router response: %d %q", recorder.Code, recorder.Body.String())
	}
}

type testHTTPInterfacePlugin struct {
	id     string
	prefix string
	body   string
}

type changingHTTPInterfacePlugin struct{ calls *int }

func (p changingHTTPInterfacePlugin) Descriptor() InterfacePluginDescriptor {
	return InterfacePluginDescriptor{ID: "example-stable", Version: "1.0.0", Prefix: "/stable"}
}

func (p changingHTTPInterfacePlugin) Routes(InterfaceFacade) []InterfaceRoute {
	*p.calls = *p.calls + 1
	body := "first"
	if *p.calls > 1 {
		body = "unexpected"
	}
	return []InterfaceRoute{{Pattern: "/stable/", Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(body))
	})}}
}

func (p testHTTPInterfacePlugin) Descriptor() InterfacePluginDescriptor {
	return InterfacePluginDescriptor{ID: p.id, Version: "1.0.0", Prefix: p.prefix}
}

func (p testHTTPInterfacePlugin) Routes(InterfaceFacade) []InterfaceRoute {
	return []InterfaceRoute{{Pattern: p.prefix + "/", Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(p.body))
	})}}
}

type testExtensionFactory struct {
	descriptor  extension.Descriptor
	plugin      InterfacePlugin
	activations int
}

func (f *testExtensionFactory) Descriptor() extension.Descriptor { return f.descriptor }
func (f *testExtensionFactory) Plugin() InterfacePlugin          { return f.plugin }
func (f *testExtensionFactory) Activate(context.Context, extensionhost.Instance) (extensionhost.Runtime, error) {
	f.activations++
	return testExtensionRuntime{}, nil
}

type testExtensionRuntime struct{}

func (testExtensionRuntime) Health(context.Context) error { return nil }
func (testExtensionRuntime) Drain(context.Context) error  { return nil }
func (testExtensionRuntime) Stop(context.Context) error   { return nil }

func testExtensionManifest(id, contributionID string, point extension.Point, exclusive []string) ExtensionManifest {
	operations := []string{"host.shared"}
	if point == extension.PointAPIInterface {
		operations = []string{"interface.http"}
	}
	return ExtensionManifest{
		APIVersion: extension.Version,
		Kind:       "PlatformExtension",
		ID:         id,
		Version:    "1.0.0",
		Modes:      []extension.Mode{extension.ModeCompiledIn},
		Contributions: []extension.Contribution{{
			ID: contributionID, Point: point, ContractVersion: extension.Version,
			HostOperations: operations, ExclusiveHostOperations: exclusive,
		}},
	}
}

func testExtensionSelection(id, contributionID string) extension.Selection {
	return extension.Selection{ImplementationID: id, ContributionID: contributionID, ContractVersion: extension.Version, Mode: extension.ModeCompiledIn, Required: true}
}

func testExtensionServer(t *testing.T, manifests []ExtensionManifest, plugins []testHTTPInterfacePlugin) (*Server, map[string]*testExtensionFactory) {
	t.Helper()
	catalog := NewCatalog(nil)
	catalog.extensionEntries = append([]ExtensionManifest(nil), manifests...)
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	factories := make(map[string]*testExtensionFactory, len(manifests))
	for index, manifest := range manifests {
		var plugin InterfacePlugin
		if manifest.Contributions[0].Point == extension.PointAPIInterface {
			plugin = plugins[index]
		}
		factories[manifest.ID] = &testExtensionFactory{descriptor: manifest.Descriptor(), plugin: plugin}
	}
	server.extensionFactoryResolver = func(manifest ExtensionManifest, _ extension.Selection) (extensionhost.Factory, error) {
		factory, found := factories[manifest.ID]
		if !found {
			return nil, fmt.Errorf("test factory %s is unavailable", manifest.ID)
		}
		return factory, nil
	}
	return server, factories
}
