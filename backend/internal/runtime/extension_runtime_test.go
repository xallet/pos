package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	extension "github.com/akive/xallet/backend/protocol/extension"
	interfaceprotocol "github.com/akive/xallet/backend/protocol/interface"
	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

func testAPIExtensionManifest() ExtensionManifest {
	return ExtensionManifest{
		APIVersion: extension.Version, Kind: "PlatformExtension", ID: "xallet.io/api-v1", Version: "1.0.0", Default: true, Driver: "http-v1",
		Platforms: []string{"darwin", "linux", "windows"}, Modes: []extension.Mode{extension.ModeCompiledIn},
		Contributions: []extension.Contribution{{ID: "http-routes", Point: extension.PointAPIInterface, ContractVersion: extension.Version, HostOperations: []string{"interface.http", "interface.facade.v1"}}},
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

func TestCompiledInFactoryResolvesByDriverRatherThanImplementationID(t *testing.T) {
	manifest := testAPIExtensionManifest()
	manifest.ID = "example.io/replacement-api"
	manifest.Default = false
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{manifest}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	composition := RuntimeComposition{ID: "replacement", Configured: true, Extensions: []extension.Selection{{
		ImplementationID: manifest.ID, ContributionID: "http-routes", ContractVersion: extension.Version,
		Mode: extension.ModeCompiledIn, Required: true,
	}}}
	server.SetRuntimeComposition(composition, nil)
	if err := server.ApplyRuntimeExtensions(context.Background(), composition); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("driver-resolved compiled extension did not publish routes: %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestDefaultCompositionSelectsV1ExtensionWithoutSelectingPackages(t *testing.T) {
	catalog := NewCatalog(nil)
	legacy := testAPIExtensionManifest()
	legacy.ID = "xallet.io/api-legacy"
	legacy.Driver = "http-legacy"
	legacy.Executable = ""
	legacy.Default = false
	legacy.Modes = []extension.Mode{extension.ModeCompiledIn}
	legacy.Contributions = []extension.Contribution{{ID: "http-routes", Point: extension.PointAPIInterface, ContractVersion: extension.Version, HostOperations: []string{"interface.http"}}}
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest(), legacy}
	catalog.pluginEntries = []PluginManifest{{ID: "xallet.io/api-v1", Version: "1.0.0"}, {ID: "example.io/observer", Version: "1.0.0"}}
	composition := DefaultRuntimeComposition(catalog)
	if composition.Configured || len(composition.Extensions) != 1 || composition.Extensions[0].Mode != extension.ModeCompiledIn {
		t.Fatalf("default extension composition = %+v", composition)
	}
	packages, err := catalog.PluginEntriesForComposition(composition)
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 1 || packages[0].ID != "example.io/observer" {
		t.Fatalf("extension implementation Package was not excluded: %+v", packages)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	for _, descriptor := range server.InterfacePlugins() {
		if descriptor.ID == "xallet-api-v1" {
			t.Fatal("declared v1 extension was mounted directly by the Kernel")
		}
	}
	server.SetRuntimeComposition(composition, packages)
	if err := server.ApplyRuntimeExtensions(context.Background(), composition); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("default extension did not publish v1: %d %s", recorder.Code, recorder.Body.String())
	}
	legacyRoute := httptest.NewRecorder()
	server.Routes().ServeHTTP(legacyRoute, httptest.NewRequest(http.MethodGet, "/api/discovery", nil))
	if legacyRoute.Code != http.StatusNotFound {
		t.Fatalf("default extension unexpectedly published legacy compatibility routes: %d %s", legacyRoute.Code, legacyRoute.Body.String())
	}
}

func TestExtensionSelectionRejectsUnavailableModesAndImplementations(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{testAPIExtensionManifest()}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	selection := testAPIExtensionSelection()
	selection.Mode = extension.ModeProcessIPC
	if _, err := server.extensionRegistrations(context.Background(), RuntimeComposition{Extensions: []extension.Selection{selection}}); err == nil {
		t.Fatal("process extension without a declared executable was admitted")
	}
	selection = testAPIExtensionSelection()
	selection.ImplementationID = "missing"
	if _, err := server.extensionRegistrations(context.Background(), RuntimeComposition{Extensions: []extension.Selection{selection}}); err == nil {
		t.Fatal("unknown extension was admitted")
	}
	selection = testAPIExtensionSelection()
	selection.Config = []byte(`{"unexpected":true}`)
	if _, err := server.extensionRegistrations(context.Background(), RuntimeComposition{Extensions: []extension.Selection{selection}}); err == nil {
		t.Fatal("undeclared extension configuration was admitted")
	}
	selection = testAPIExtensionSelection()
	selection.Required = false
	if _, err := server.extensionRegistrations(context.Background(), RuntimeComposition{Extensions: []extension.Selection{selection}}); err != nil {
		t.Fatalf("optional extension was rejected before activation: %v", err)
	}
}

func TestProcessHTTPExtensionRequiresExplicitRoutePrefix(t *testing.T) {
	if _, err := extensionHTTPPrefix(nil); err == nil || !strings.Contains(err.Error(), "config.prefix") {
		t.Fatalf("missing process HTTP prefix error = %v", err)
	}
}

func TestOptionalExtensionFailureIsVisibleWithoutBlockingHealthyComposition(t *testing.T) {
	manifest := testAPIExtensionManifest()
	manifest.ID = "example.io/optional-api"
	manifest.Default = false
	manifest.Modes = []extension.Mode{extension.ModeProcessIPC}
	manifest.Executable = "not-installed"
	manifest.ConfigSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"prefix":{"type":"string"}},"required":["prefix"]}`)
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{manifest}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, nil))
	composition := RuntimeComposition{ID: "optional", Configured: true, Extensions: []extension.Selection{{
		ImplementationID: manifest.ID, ContributionID: "http-routes", ContractVersion: extension.Version,
		Mode: extension.ModeProcessIPC, Required: false, Config: json.RawMessage(`{"prefix":"/optional"}`),
	}}}
	server.SetRuntimeComposition(composition, nil)
	if err := server.ApplyRuntimeExtensions(context.Background(), composition); err != nil {
		t.Fatal(err)
	}
	statuses := server.ExtensionStatuses()
	if len(statuses) != 1 || !statuses[0].Selected || statuses[0].Active || len(statuses[0].Warnings) == 0 {
		t.Fatalf("optional extension status = %+v", statuses)
	}
	if strings.Contains(strings.Join(statuses[0].Warnings, " "), "not-installed") {
		t.Fatalf("extension status leaked executable details: %+v", statuses)
	}
}

func TestSelectedProcessHTTPPlatformExtensionServesThroughKernel(t *testing.T) {
	root := t.TempDir()
	packages := filepath.Join(root, "dist", "packages")
	if err := os.MkdirAll(packages, 0o700); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(packages, "xallet-test-api-extension")
	script := "#!/bin/sh\nXALLET_RUNTIME_EXTENSION_HELPER=1 XALLET_RUNTIME_EXTENSION_ID=example.io/external-api exec \"" + os.Args[0] + "\" -test.run=TestRuntimeProcessHTTPPlatformExtensionHelper\n"
	if err := os.WriteFile(launcher, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := testAPIExtensionManifest()
	manifest.ID = "example.io/external-api"
	manifest.Modes = []extension.Mode{extension.ModeProcessIPC}
	manifest.Executable = filepath.Base(launcher)
	manifest.ConfigSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"prefix":{"type":"string"}},"required":["prefix"]}`)
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{manifest}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, nil))
	if err := server.StartInterfaceFacade(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.StopInterfaceFacade(context.Background()) }()
	selection := extension.Selection{ImplementationID: manifest.ID, ContributionID: "http-routes", ContractVersion: extension.Version, Mode: extension.ModeProcessIPC, Required: true, Config: json.RawMessage(`{"prefix":"/external"}`)}
	composition := RuntimeComposition{ID: "external-v1", Extensions: []extension.Selection{selection}}
	accepted, _, err := server.ApplyRuntimeComposition(context.Background(), RuntimeCompositionMutation{Composition: composition})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _, _ = server.ApplyRuntimeComposition(context.Background(), RuntimeCompositionMutation{Composition: RuntimeComposition{ID: "without-external"}, ExpectedRevision: uint64Pointer(accepted.Revision)})
	}()
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/external/hello", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "external extension" {
		t.Fatalf("external extension was not served through Kernel HTTP routing: %d %q", recorder.Code, recorder.Body.String())
	}
}

func TestSelectedProcessStdioHTTPPlatformExtensionServesThroughKernel(t *testing.T) {
	root := t.TempDir()
	packages := filepath.Join(root, "dist", "packages")
	if err := os.MkdirAll(packages, 0o700); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(packages, "xallet-test-stdio-api-extension")
	script := "#!/bin/sh\nXALLET_RUNTIME_EXTENSION_STDIO_HELPER=1 XALLET_RUNTIME_EXTENSION_ID=example.io/external-stdio-api exec \"" + os.Args[0] + "\" -test.run=TestRuntimeProcessHTTPPlatformExtensionHelper\n"
	if err := os.WriteFile(launcher, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := testAPIExtensionManifest()
	manifest.ID = "example.io/external-stdio-api"
	manifest.Modes = []extension.Mode{extension.ModeProcessStdio}
	manifest.Executable = filepath.Base(launcher)
	manifest.ConfigSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"prefix":{"type":"string"}},"required":["prefix"]}`)
	catalog := NewCatalog(nil)
	catalog.extensionEntries = []ExtensionManifest{manifest}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, nil))
	if err := server.StartInterfaceFacade(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = server.StopInterfaceFacade(context.Background()) }()
	selection := extension.Selection{ImplementationID: manifest.ID, ContributionID: "http-routes", ContractVersion: extension.Version, Mode: extension.ModeProcessStdio, Required: true, Config: json.RawMessage(`{"prefix":"/external-stdio"}`)}
	composition := RuntimeComposition{ID: "external-stdio-v1", Extensions: []extension.Selection{selection}}
	accepted, _, err := server.ApplyRuntimeComposition(context.Background(), RuntimeCompositionMutation{Composition: composition})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _, _ = server.ApplyRuntimeComposition(context.Background(), RuntimeCompositionMutation{Composition: RuntimeComposition{ID: "without-external-stdio"}, ExpectedRevision: uint64Pointer(accepted.Revision)})
	}()
	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/external-stdio/hello", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "external extension" {
		t.Fatalf("external stdio extension was not served through Kernel HTTP routing: %d %q", recorder.Code, recorder.Body.String())
	}
}

// TestRuntimeProcessHTTPPlatformExtensionHelper is launched only by the
// selected-process test above. It is intentionally a separately executable
// child so the test exercises installed-artifact resolution and lifecycle.
func TestRuntimeProcessHTTPPlatformExtensionHelper(t *testing.T) {
	if os.Getenv("XALLET_RUNTIME_EXTENSION_HELPER") != "1" {
		if os.Getenv("XALLET_RUNTIME_EXTENSION_STDIO_HELPER") != "1" {
			return
		}
	}
	descriptor := testAPIExtensionManifest().Descriptor()
	descriptor.ID = os.Getenv("XALLET_RUNTIME_EXTENSION_ID")
	if os.Getenv("XALLET_RUNTIME_EXTENSION_STDIO_HELPER") == "1" {
		descriptor.Modes = []extension.Mode{extension.ModeProcessStdio}
		if err := transportipc.ServeExtensionStdio(context.Background(), os.Stdin, os.Stdout, func(_ context.Context, request extension.IPCRequest) extension.IPCResponse {
			switch request.Operation {
			case extension.IPCHandshake:
				return extension.IPCResponse{OK: true, Descriptor: descriptor}
			case extension.IPCHealth, extension.IPCDrain:
				return extension.IPCResponse{OK: true}
			case extension.IPCInvoke:
				var incoming interfaceprotocol.Request
				if err := json.Unmarshal(request.Invocation.Payload, &incoming); err != nil {
					return extension.IPCResponse{Error: "invalid interface request"}
				}
				payload, _ := json.Marshal(interfaceprotocol.NewResponse(incoming, http.StatusOK, nil, []byte("external extension")))
				return extension.IPCResponse{OK: true, Payload: payload}
			default:
				return extension.IPCResponse{Error: "unsupported operation"}
			}
		}); err != nil {
			os.Exit(4)
		}
		return
	}
	endpoint := os.Getenv("XALLET_EXTENSION_IPC_ENDPOINT")
	if endpoint == "" {
		os.Exit(2)
	}
	if os.Getenv("XALLET_INTERFACE_FACADE_ENDPOINT") == "" {
		os.Exit(5)
	}
	descriptor.Modes = []extension.Mode{extension.ModeProcessIPC}
	server, err := transportipc.NewExtensionServer(endpoint, func(_ context.Context, request extension.IPCRequest) extension.IPCResponse {
		switch request.Operation {
		case extension.IPCHandshake:
			return extension.IPCResponse{OK: true, Descriptor: descriptor}
		case extension.IPCHealth, extension.IPCDrain:
			return extension.IPCResponse{OK: true}
		case extension.IPCInvoke:
			var incoming interfaceprotocol.Request
			if err := json.Unmarshal(request.Invocation.Payload, &incoming); err != nil {
				return extension.IPCResponse{Error: "invalid interface request"}
			}
			payload, _ := json.Marshal(interfaceprotocol.NewResponse(incoming, http.StatusOK, nil, []byte("external extension")))
			return extension.IPCResponse{OK: true, Payload: payload}
		default:
			return extension.IPCResponse{Error: "unsupported operation"}
		}
	})
	if err != nil {
		os.Exit(3)
	}
	if err := server.Serve(context.Background()); err != nil {
		os.Exit(4)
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
