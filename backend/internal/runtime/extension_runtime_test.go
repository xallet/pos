package runtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	extension "github.com/akive/xallet/backend/protocol/extension"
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
