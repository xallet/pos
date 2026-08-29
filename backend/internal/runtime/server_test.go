package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

type fakeRunner struct {
	calls []string
}

func (f *fakeRunner) Run(ctx context.Context, dir string, environment map[string]string, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return []byte("ok"), nil
}

func TestAllowedCORSOriginIncludesExtensionLinkClients(t *testing.T) {
	origins := []string{
		"tauri://localhost",
		"xallet-extension://abc123",
		"vendor-extension://abc123",
	}
	for _, origin := range origins {
		if !allowedCORSOrigin(origin) {
			t.Fatalf("expected extension origin %s to be allowed", origin)
		}
	}
}

func TestAllowedCORSOriginRejectsRemoteAndMalformedOrigins(t *testing.T) {
	for _, origin := range []string{"https://example.com", "http://localhost", "xallet://abc123/path", "not-an-origin"} {
		if allowedCORSOrigin(origin) {
			t.Fatalf("expected origin %q to be rejected", origin)
		}
	}
}

func TestCORSAllowsTauriDesktopOrigin(t *testing.T) {
	handler := withCORS(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodOptions, "/v1/entity", nil)
	req.Header.Set("Origin", "tauri://localhost")
	res := httptest.NewRecorder()

	handler.ServeHTTP(res, req)

	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "tauri://localhost" {
		t.Fatalf("allow origin = %q, want tauri://localhost", got)
	}
	if got := res.Code; got != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", got, http.StatusNoContent)
	}
}

func TestHealthIdentifiesCompatibleXalletRuntime(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("health status = %d, want %d", response.Code, http.StatusOK)
	}
	var payload map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode health response: %v", err)
	}
	if payload["service"] != "xalletd" || payload["protocol"] != RuntimeProtocol || payload["version"] != RuntimeVersion {
		t.Fatalf("unexpected runtime health identity: %#v", payload)
	}
}

func TestServerListsCatalogAndStartsLoad(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	runner := &fakeRunner{}
	supervisor := NewSupervisor(root, HostDesktop, store, runner)
	operations := &[]string{}
	mu := &sync.Mutex{}
	supervisor.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: EngineInventory{
			EngineID:     EngineDocker,
			Available:    true,
			Health:       "healthy",
			Capabilities: []string{"image.oci"},
		}}),
		NewContainerEngineRegistry(&fakeContainerEngine{
			id:  EngineDocker,
			mu:  mu,
			ops: operations,
		}),
	)
	server := NewServer(HostDesktop, catalog, store, supervisor)

	req := httptest.NewRequest(http.MethodGet, "/api/catalog?host=desktop", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected catalog status 200, got %d", res.Code)
	}

	var catalogResponse []Manifest
	if err := json.NewDecoder(res.Body).Decode(&catalogResponse); err != nil {
		t.Fatalf("decode catalog response: %v", err)
	}
	if len(catalogResponse) == 0 {
		t.Fatal("expected desktop catalog entries")
	}
	telegram, ok := catalog.GetByServiceID("telegram-headless")
	if !ok {
		t.Fatal("expected telegram registry load")
	}
	if _, err := uuid.Parse(telegram.ID); err != nil {
		t.Fatalf("expected generated load UUID, got %q: %v", telegram.ID, err)
	}
	if telegram.ID == telegram.ServiceID {
		t.Fatalf("load UUID must be separate from service id %q", telegram.ServiceID)
	}
	driver := telegram.Hosts[HostDesktop].Driver
	if driver == nil || driver.Kind != DriverOCI || driver.Image != "ghcr.io/xallet/telegram-bot-api:latest" {
		t.Fatalf("expected managed OCI registry driver, got %+v", driver)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/loads/"+telegram.ID+"/start", bytes.NewReader(nil))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected start status 200, got %d: %s", res.Code, res.Body.String())
	}
	if len(runner.calls) != 0 {
		t.Fatalf("expected managed OCI start to bypass the process runner, got %v", runner.calls)
	}
	want := []string{
		"docker pull ghcr.io/xallet/telegram-bot-api:latest",
		"docker create main xallet-" + telegram.ID + "-main-1",
		"docker start xallet-" + telegram.ID + "-main-1",
		"docker inspect xallet-" + telegram.ID + "-main-1",
	}
	if strings.Join(*operations, "\n") != strings.Join(want, "\n") {
		t.Fatalf("unexpected OCI lifecycle\nwant:\n%s\n\ngot:\n%s", strings.Join(want, "\n"), strings.Join(*operations, "\n"))
	}

	state, ok := store.Get(telegram.ID)
	if !ok {
		t.Fatal("missing telegram state")
	}
	if state.Status != StatusRunning {
		t.Fatalf("expected telegram running, got %s", state.Status)
	}
}

func TestServerAcceptsDeclarativeLoadDesiredState(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(
		HostDesktop,
		catalog,
		store,
		NewSupervisor(root, HostDesktop, store, &fakeRunner{}),
	)
	telegram, ok := catalog.GetByServiceID("telegram-headless")
	if !ok {
		t.Fatal("expected telegram registry load")
	}

	req := httptest.NewRequest(
		http.MethodPut,
		"/api/loads/"+telegram.ID+"/desired",
		strings.NewReader(`{"status":"running"}`),
	)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusAccepted {
		t.Fatalf("expected desired-state status 202, got %d: %s", res.Code, res.Body.String())
	}
	state, ok := store.Get(telegram.ID)
	if !ok {
		t.Fatal("missing telegram state")
	}
	if state.DesiredStatus != StatusRunning || state.Status != StatusStopped {
		t.Fatalf("expected running desired state without client-owned execution, got %+v", state)
	}
}

func TestUnsupportedHostStartReturnsBadGateway(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostWebExtension, catalog)
	server := NewServer(
		HostWebExtension,
		catalog,
		store,
		NewSupervisor(root, HostWebExtension, store, &fakeRunner{}),
	)
	whatsapp, ok := catalog.GetByServiceID("whatsapp-headless")
	if !ok {
		t.Fatal("expected whatsapp registry load")
	}

	req := httptest.NewRequest(http.MethodPost, "/api/loads/"+whatsapp.ID+"/start", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadGateway {
		t.Fatalf("expected unsupported load to return 502, got %d", res.Code)
	}
}

func TestServerResolvesLoadByServiceID(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodGet, "/api/loads/by-service-id/telegram-headless", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected service id resolver status 200, got %d: %s", res.Code, res.Body.String())
	}
	var view Load
	if err := json.NewDecoder(res.Body).Decode(&view); err != nil {
		t.Fatalf("decode load view: %v", err)
	}
	if view.ServiceID != "telegram-headless" {
		t.Fatalf("expected service id in response, got %+v", view)
	}
	if _, err := uuid.Parse(view.LoadID); err != nil {
		t.Fatalf("expected generated load UUID, got %q: %v", view.LoadID, err)
	}
	if got := res.Header().Get("Content-Location"); got != "/api/loads/"+view.LoadID {
		t.Fatalf("expected canonical load location, got %q", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/loads/telegram-headless", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected service id to be rejected as a non-UUID load path, got %d", res.Code)
	}
}

func TestServerPocketsExposeLoadUUIDAsPocketID(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))
	telegram, ok := catalog.GetByServiceID("telegram-headless")
	if !ok {
		t.Fatal("expected telegram registry load")
	}

	req := httptest.NewRequest(http.MethodGet, "/api/pockets", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected pockets list status 200, got %d: %s", res.Code, res.Body.String())
	}
	var pockets []PocketView
	if err := json.NewDecoder(res.Body).Decode(&pockets); err != nil {
		t.Fatalf("decode pockets list: %v", err)
	}
	var pocketID string
	for _, pocket := range pockets {
		if len(pocket.Loads) == 1 && pocket.Loads[0].LoadID == telegram.ID {
			pocketID = pocket.PocketID
			break
		}
	}
	if pocketID == "" || pocketID == telegram.ID {
		t.Fatalf("expected independent pocket id for telegram load %q, got %q", telegram.ID, pocketID)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/pockets/"+pocketID, nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected pocket view status 200, got %d: %s", res.Code, res.Body.String())
	}
	var view PocketView
	if err := json.NewDecoder(res.Body).Decode(&view); err != nil {
		t.Fatalf("decode pocket view: %v", err)
	}
	if view.PocketID != pocketID || view.Loads[0].PocketID != pocketID || view.Loads[0].LoadID != telegram.ID {
		t.Fatalf("expected independent pocket/load ids, got %#v", view)
	}
	if len(view.Loads) != 1 || view.Loads[0].LoadID != telegram.ID || view.Loads[0].ServiceID != telegram.ServiceID {
		t.Fatalf("expected singleton pocket load, got %#v", view.Loads)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/pockets/"+pocketID+"/loads", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected pocket loads status 200, got %d: %s", res.Code, res.Body.String())
	}
	var loads []Load
	if err := json.NewDecoder(res.Body).Decode(&loads); err != nil {
		t.Fatalf("decode pocket loads: %v", err)
	}
	if len(loads) != 1 || loads[0].LoadID != telegram.ID {
		t.Fatalf("expected telegram load in pocket, got %#v", loads)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/pockets/telegram-headless", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected non-UUID pocket path to be rejected, got %d", res.Code)
	}
}

func TestServerCreatesPocketIntentWithItems(t *testing.T) {
	catalog := NewCatalog(nil)
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))

	request := httptest.NewRequest(http.MethodPost, "/api/pockets", strings.NewReader(`{
		"name":"customer-support",
		"items":[
			{"id":"support-runtime","kind":"virtualizer","runner":"vz","desiredStatus":"running"},
			{"id":"telegram-adapter","kind":"container","source":"telegram-headless","desiredStatus":"running"}
		]
	}`))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("expected pocket creation status 201, got %d: %s", response.Code, response.Body.String())
	}
	var view PocketView
	if err := json.NewDecoder(response.Body).Decode(&view); err != nil {
		t.Fatalf("decode pocket view: %v", err)
	}
	if _, err := uuid.Parse(view.PocketID); err != nil {
		t.Fatalf("expected generated pocket UUID, got %q: %v", view.PocketID, err)
	}
	if len(view.Items) != 2 || len(view.Loads) != 2 {
		t.Fatalf("expected two declared items and two materialized loads, got items=%+v loads=%+v", view.Items, view.Loads)
	}
	if view.Items[0].LoadIDs[0] != view.Loads[0].LoadID || view.Items[1].LoadIDs[0] != view.Loads[1].LoadID {
		t.Fatalf("expected each item to reference its materialized load: items=%+v loads=%+v", view.Items, view.Loads)
	}
	if view.Items[0].Kind != PocketItemVirtualizer || view.Items[1].Kind != PocketItemContainer {
		t.Fatalf("unexpected pocket item kinds: %+v", view.Items)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/pockets/"+view.PocketID, nil)
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected pocket lookup status 200, got %d: %s", response.Code, response.Body.String())
	}
	var loaded PocketView
	if err := json.NewDecoder(response.Body).Decode(&loaded); err != nil {
		t.Fatalf("decode loaded pocket view: %v", err)
	}
	if loaded.PocketID != view.PocketID || len(loaded.Items) != 2 {
		t.Fatalf("pocket intent did not persist: %+v", loaded)
	}
}

func TestServerLoadsExposeCanonicalLoadViews(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodGet, "/api/loads", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected loads status 200, got %d: %s", res.Code, res.Body.String())
	}
	var loads []Load
	if err := json.NewDecoder(res.Body).Decode(&loads); err != nil {
		t.Fatalf("decode loads: %v", err)
	}
	if len(loads) == 0 || loads[0].LoadID == "" || loads[0].ServiceID == "" {
		t.Fatalf("expected canonical load identities, got %#v", loads)
	}
	if loads[0].ItemID == "" || loads[0].Kind == "" {
		t.Fatalf("expected load to identify its Pocket item and runtime kind, got %#v", loads[0])
	}
	req = httptest.NewRequest(http.MethodGet, "/api/loads/"+loads[0].LoadID, nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected canonical load lookup 200, got %d: %s", res.Code, res.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/loads/"+loads[0].LoadID+"/status", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected canonical load status 200, got %d: %s", res.Code, res.Body.String())
	}
}

func TestServerPocketDesiredUsesLoadState(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(
		HostDesktop,
		catalog,
		store,
		NewSupervisor(root, HostDesktop, store, &fakeRunner{}),
	)
	whatsapp, ok := catalog.GetByServiceID("whatsapp-headless")
	if !ok {
		t.Fatal("expected whatsapp registry load")
	}

	req := httptest.NewRequest(
		http.MethodPut,
		"/api/pockets/"+whatsapp.ID+"/desired",
		strings.NewReader(`{"status":"running"}`),
	)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusAccepted {
		t.Fatalf("expected desired-state status 202, got %d: %s", res.Code, res.Body.String())
	}
	state, ok := store.Get(whatsapp.ID)
	if !ok {
		t.Fatal("missing whatsapp state")
	}
	if state.DesiredStatus != StatusRunning {
		t.Fatalf("expected desired running status, got %q", state.DesiredStatus)
	}
}

func TestPersistentStoreKeepsGeneratedLoadIDAcrossRestart(t *testing.T) {
	root := writeTestRegistry(t)
	firstCatalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load first registry catalog: %v", err)
	}
	firstLoad, ok := firstCatalog.GetByServiceID("telegram-headless")
	if !ok {
		t.Fatal("expected telegram registry load")
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	firstStore, err := NewPersistentStore(HostDesktop, firstCatalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	if err := firstStore.ControlPlane().Close(); err != nil {
		t.Fatalf("close first control plane: %v", err)
	}

	reloadedCatalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("reload registry catalog: %v", err)
	}
	beforeRestore, _ := reloadedCatalog.GetByServiceID("telegram-headless")
	if beforeRestore.ID == firstLoad.ID {
		t.Fatal("fresh catalog unexpectedly reused an unpersisted generated UUID")
	}
	restartedStore, err := NewPersistentStore(HostDesktop, reloadedCatalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	defer restartedStore.ControlPlane().Close()

	restored, ok := reloadedCatalog.GetByServiceID("telegram-headless")
	if !ok {
		t.Fatal("expected restored telegram registry load")
	}
	if restored.ID != firstLoad.ID {
		t.Fatalf("expected stable load UUID %q, got %q", firstLoad.ID, restored.ID)
	}
	state, ok := restartedStore.Get(restored.ID)
	if !ok || state.ServiceID != restored.ServiceID {
		t.Fatalf("expected restored load state keyed by UUID, got %+v", state)
	}
}

func TestServerListsDynamicRegistryHosts(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodGet, "/api/hosts", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected hosts status 200, got %d", res.Code)
	}

	var payload struct {
		Active HostKind   `json:"active"`
		Hosts  []HostKind `json:"hosts"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatalf("decode hosts response: %v", err)
	}
	if !containsHost(payload.Hosts, HostKind("render")) {
		t.Fatalf("expected dynamic render host in %v", payload.Hosts)
	}
	if containsHost(payload.Hosts, HostKind("vercel")) {
		t.Fatalf("did not expect hardcoded vercel host in %v", payload.Hosts)
	}
}

func TestServerExposesNodeDiscovery(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodGet, "/.well-known/xallet-node", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected discovery status 200, got %d: %s", res.Code, res.Body.String())
	}

	var discovery NodeDiscovery
	if err := json.NewDecoder(res.Body).Decode(&discovery); err != nil {
		t.Fatalf("decode discovery: %v", err)
	}
	if discovery.Service != "xalletd" {
		t.Fatalf("expected xalletd service, got %s", discovery.Service)
	}
	if discovery.Host != HostDesktop {
		t.Fatalf("expected desktop host, got %s", discovery.Host)
	}
	if discovery.Endpoints["pairingClaim"] != "/api/pairing/claim" {
		t.Fatalf("expected pairing claim endpoint, got %v", discovery.Endpoints)
	}
	if !containsPeerRole(discovery.PeerRoles, PeerRoleLink) {
		t.Fatalf("expected link peer role in discovery roles %v", discovery.PeerRoles)
	}
	if !containsString(discovery.Capabilities, "core.runtime") {
		t.Fatalf("expected core.runtime capability in %v", discovery.Capabilities)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/identity", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected identity status 200, got %d: %s", res.Code, res.Body.String())
	}
	identityBody := res.Body.String()
	var identity LocalNodeIdentityView
	if err := json.Unmarshal([]byte(identityBody), &identity); err != nil {
		t.Fatalf("decode identity: %v", err)
	}
	if identity.NodeID == "" || identity.PublicKey == "" {
		t.Fatalf("expected local identity, got %+v", identity)
	}
	if strings.Contains(identityBody, "privateKey") {
		t.Fatal("identity endpoint leaked private key")
	}
}

func TestPersistentStoreRestoresLocalIdentity(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")

	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatalf("read local identity: %v", err)
	}
	if identity.NodeID == "" {
		t.Fatal("expected generated local node id")
	}
	if identity.PublicKey == "" {
		t.Fatal("expected generated local public key")
	}

	restored, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	restoredIdentity, err := restored.LocalIdentity()
	if err != nil {
		t.Fatalf("read restored local identity: %v", err)
	}
	if restoredIdentity.NodeID != identity.NodeID {
		t.Fatalf("expected restored node id %s, got %s", identity.NodeID, restoredIdentity.NodeID)
	}
	if restoredIdentity.PublicKey != identity.PublicKey {
		t.Fatal("expected restored public key to match original")
	}
}

func TestPersistentStoreRestoresActivePairingToken(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	token, err := store.CreatePairingToken(PairingTokenInput{
		EntityID:         "entity-main",
		AllowedPeerRoles: []PeerRole{PeerRoleLink},
		TTLSeconds:       600,
	})
	if err != nil {
		t.Fatalf("create pairing token: %v", err)
	}
	if err := store.ControlPlane().Close(); err != nil {
		t.Fatalf("close first control plane: %v", err)
	}

	restarted, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	defer restarted.ControlPlane().Close()
	key := newTestNodeKey(t)
	claim := signedPairingClaim(t, token.Token, key, NodeRecordInput{
		NodeID:    "link-after-restart",
		EntityID:  "entity-main",
		PeerRole:  PeerRoleLink,
		Placement: NodePlacementDevice,
		Platform:  "ios",
		PublicKey: key.publicKey,
	})
	node, err := restarted.ClaimPairingToken(claim)
	if err != nil {
		t.Fatalf("claim restored pairing token: %v", err)
	}
	if node.NodeID != "link-after-restart" || node.TrustLevel != NodeTrustPaired {
		t.Fatalf("unexpected paired node: %+v", node)
	}
}

func TestServerPairsNodeWithToken(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	tokenPayload := bytes.NewBuffer(nil)
	if err := json.NewEncoder(tokenPayload).Encode(PairingTokenInput{
		EntityID:         "entity-ada",
		AllowedPeerRoles: []PeerRole{PeerRoleLink},
		TTLSeconds:       60,
	}); err != nil {
		t.Fatalf("encode token payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/pairing/tokens", tokenPayload)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected pairing token status 201, got %d: %s", res.Code, res.Body.String())
	}

	var token PairingToken
	if err := json.NewDecoder(res.Body).Decode(&token); err != nil {
		t.Fatalf("decode pairing token: %v", err)
	}
	if token.Token == "" {
		t.Fatal("expected pairing token value")
	}
	if token.EntityID != "entity-ada" {
		t.Fatalf("expected token entity entity-ada, got %s", token.EntityID)
	}
	if len(token.AllowedPeerRoles) != 1 || token.AllowedPeerRoles[0] != PeerRoleLink {
		t.Fatalf("expected link-only token, got %v", token.AllowedPeerRoles)
	}

	nodeKey := newTestNodeKey(t)
	claimPayload := bytes.NewBuffer(nil)
	claimInput := signedPairingClaim(t, token.Token, nodeKey, NodeRecordInput{
		NodeID:       "chrome-link-1",
		EntityID:     "entity-ada",
		PeerRole:     PeerRoleLink,
		Placement:    NodePlacementDevice,
		Platform:     "chrome",
		Capabilities: []string{"browser.context", "browser.tabs"},
		TrustLevel:   NodeTrustUntrusted,
	})
	if err := json.NewEncoder(claimPayload).Encode(claimInput); err != nil {
		t.Fatalf("encode claim payload: %v", err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/pairing/claim", claimPayload)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected pairing claim status 201, got %d: %s", res.Code, res.Body.String())
	}

	var claim PairingClaimResult
	if err := json.NewDecoder(res.Body).Decode(&claim); err != nil {
		t.Fatalf("decode pairing claim: %v", err)
	}
	if claim.Node.NodeID != "chrome-link-1" {
		t.Fatalf("expected paired node chrome-link-1, got %s", claim.Node.NodeID)
	}
	if claim.Node.TrustLevel != NodeTrustPaired {
		t.Fatalf("expected paired trust after claim, got %s", claim.Node.TrustLevel)
	}
	if claim.Node.PeerRole != PeerRoleLink || claim.Node.ParentNodeID != token.GatewayNodeID {
		t.Fatalf("expected Link peer attached to pairing gateway %q, got %+v", token.GatewayNodeID, claim.Node)
	}
	if claim.Node.PublicKey != nodeKey.publicKey {
		t.Fatalf("expected paired node public key to persist")
	}
	if claim.Discovery.Endpoints["syncEvents"] != "/api/sync/events" {
		t.Fatalf("expected sync endpoint in discovery, got %v", claim.Discovery.Endpoints)
	}

	node, ok := store.GetNode("chrome-link-1")
	if !ok {
		t.Fatal("expected claimed node to be registered")
	}
	if node.TrustLevel != NodeTrustPaired {
		t.Fatalf("expected stored node paired trust, got %s", node.TrustLevel)
	}

	claimPayload = bytes.NewBuffer(nil)
	reuseInput := signedPairingClaim(t, token.Token, newTestNodeKey(t), NodeRecordInput{
		NodeID:       "chrome-link-2",
		EntityID:     "entity-ada",
		PeerRole:     PeerRoleLink,
		Placement:    NodePlacementDevice,
		Platform:     "chrome",
		Capabilities: []string{"browser.context"},
	})
	if err := json.NewEncoder(claimPayload).Encode(reuseInput); err != nil {
		t.Fatalf("encode reuse claim payload: %v", err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/pairing/claim", claimPayload)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusConflict {
		t.Fatalf("expected pairing token reuse status 409, got %d: %s", res.Code, res.Body.String())
	}
}

func TestServerRejectsUnsignedPairingClaim(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	tokenPayload := bytes.NewBuffer(nil)
	if err := json.NewEncoder(tokenPayload).Encode(PairingTokenInput{
		EntityID: "entity-ada",
	}); err != nil {
		t.Fatalf("encode token payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/pairing/tokens", tokenPayload)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected pairing token status 201, got %d: %s", res.Code, res.Body.String())
	}

	var token PairingToken
	if err := json.NewDecoder(res.Body).Decode(&token); err != nil {
		t.Fatalf("decode pairing token: %v", err)
	}

	nodeKey := newTestNodeKey(t)
	claimPayload := bytes.NewBuffer(nil)
	if err := json.NewEncoder(claimPayload).Encode(PairingClaimInput{
		Token: token.Token,
		Node: NodeRecordInput{
			NodeID:       "chrome-link-unsigned",
			EntityID:     "entity-ada",
			PeerRole:     PeerRoleLink,
			Placement:    NodePlacementDevice,
			Platform:     "chrome",
			Capabilities: []string{"browser.context"},
			PublicKey:    nodeKey.publicKey,
		},
	}); err != nil {
		t.Fatalf("encode claim payload: %v", err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/pairing/claim", claimPayload)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected unsigned pairing claim status 400, got %d: %s", res.Code, res.Body.String())
	}
}

func TestServerRejectsPairingRoleOutsideTokenScope(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	tokenPayload := bytes.NewBuffer(nil)
	if err := json.NewEncoder(tokenPayload).Encode(PairingTokenInput{
		EntityID:         "entity-ada",
		AllowedPeerRoles: []PeerRole{PeerRoleLink},
	}); err != nil {
		t.Fatalf("encode token payload: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/pairing/tokens", tokenPayload)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected pairing token status 201, got %d: %s", res.Code, res.Body.String())
	}

	var token PairingToken
	if err := json.NewDecoder(res.Body).Decode(&token); err != nil {
		t.Fatalf("decode pairing token: %v", err)
	}

	claimPayload := bytes.NewBuffer(nil)
	if err := json.NewEncoder(claimPayload).Encode(PairingClaimInput{
		Token: token.Token,
		Node: NodeRecordInput{
			NodeID:   "remote-host-1",
			EntityID: "entity-ada",
			NodeKind: NodeKindHost, PeerRole: PeerRoleMain,
			Placement:    NodePlacementRemote,
			Platform:     "linux",
			Capabilities: []string{"core.runtime"},
		},
	}); err != nil {
		t.Fatalf("encode host claim payload: %v", err)
	}
	req = httptest.NewRequest(http.MethodPost, "/api/pairing/claim", claimPayload)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected out-of-scope pairing role status 400, got %d: %s", res.Code, res.Body.String())
	}
}

func TestServerIngestsAndListsAdapterEvents(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	payload := strings.NewReader(`{
		"provider": "telegram",
		"providerAccountId": "bot:local",
		"channelId": "chat-123",
		"channelName": "Family",
		"senderId": "user-42",
		"senderName": "Ada",
		"text": "hello from telegram",
		"payload": {"messageId": "msg-1"}
	}`)
	req := httptest.NewRequest(http.MethodPost, "/api/adapters/telegram-headless/events", payload)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusCreated {
		t.Fatalf("expected ingest status 201, got %d: %s", res.Code, res.Body.String())
	}

	var event ChannelEvent
	if err := json.NewDecoder(res.Body).Decode(&event); err != nil {
		t.Fatalf("decode event response: %v", err)
	}
	if event.AdapterID != "telegram-headless" {
		t.Fatalf("expected adapter telegram-headless, got %s", event.AdapterID)
	}
	if event.Provider != "telegram" {
		t.Fatalf("expected provider telegram, got %s", event.Provider)
	}
	if event.EventType != "message" {
		t.Fatalf("expected default event type message, got %s", event.EventType)
	}
	if event.Text != "hello from telegram" {
		t.Fatalf("unexpected event text: %s", event.Text)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/events?limit=10", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected list status 200, got %d: %s", res.Code, res.Body.String())
	}

	var list struct {
		Events []ChannelEvent `json:"events"`
	}
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		t.Fatalf("decode events list: %v", err)
	}
	if len(list.Events) != 1 {
		t.Fatalf("expected one event, got %d", len(list.Events))
	}
	if list.Events[0].ID != event.ID {
		t.Fatalf("expected listed event %s, got %s", event.ID, list.Events[0].ID)
	}
}

func TestServerRejectsEventWithoutAdapter(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(`{"provider":"telegram"}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected status 400, got %d", res.Code)
	}
}

func TestServerRegistersAndListsNodes(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	payload := strings.NewReader(`{
		"nodeId": "chrome-peer-1",
		"entityId": "entity-ada",
		"peerRole": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs", "page.capture", "browser.index", "link.outbox"],
		"publicKey": "test-public-key",
		"trustLevel": "paired",
		"syncCursor": "evt-10"
	}`)
	req := httptest.NewRequest(http.MethodPost, "/api/nodes", payload)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusCreated {
		t.Fatalf("expected node register status 201, got %d: %s", res.Code, res.Body.String())
	}

	var node NodeRecord
	if err := json.NewDecoder(res.Body).Decode(&node); err != nil {
		t.Fatalf("decode node response: %v", err)
	}
	if node.NodeID != "chrome-peer-1" {
		t.Fatalf("expected node id chrome-peer-1, got %s", node.NodeID)
	}
	if node.EntityID != "entity-ada" {
		t.Fatalf("expected entity entity-ada, got %s", node.EntityID)
	}
	if node.PeerRole != PeerRoleLink {
		t.Fatalf("expected link peer role, got %s", node.PeerRole)
	}
	if node.Placement != NodePlacementDevice {
		t.Fatalf("expected device placement, got %s", node.Placement)
	}
	if node.TrustLevel != NodeTrustPaired {
		t.Fatalf("expected paired trust, got %s", node.TrustLevel)
	}
	if len(node.Capabilities) != 5 {
		t.Fatalf("expected five capabilities, got %d", len(node.Capabilities))
	}

	req = httptest.NewRequest(http.MethodGet, "/api/nodes/chrome-peer-1", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected get node status 200, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/nodes", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected list nodes status 200, got %d: %s", res.Code, res.Body.String())
	}

	var list struct {
		Nodes []NodeTopology `json:"nodes"`
	}
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		t.Fatalf("decode node list: %v", err)
	}
	if len(list.Nodes) != 1 {
		t.Fatalf("expected one node, got %d", len(list.Nodes))
	}
	if list.Nodes[0].NodeID != "chrome-peer-1" {
		t.Fatalf("expected listed node chrome-peer-1, got %s", list.Nodes[0].NodeID)
	}
	if len(list.Nodes[0].Peers) != 1 || list.Nodes[0].Peers[0].PeerID != "chrome-peer-1" || list.Nodes[0].Peers[0].PeerRole != PeerRoleLink {
		t.Fatalf("expected chrome Link peer below the node, got %+v", list.Nodes[0].Peers)
	}
}

func TestServerGroupsLinkPeersUnderTheirNode(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))
	for _, payload := range []string{
		`{"nodeId":"mac-1","entityId":"entity-ada","nodeKind":"host","peerRole":"main","placement":"device","platform":"darwin","capabilities":["core.runtime"],"trustLevel":"trusted"}`,
		`{"nodeId":"desktop-link-mac-1","entityId":"entity-ada","peerRole":"link","parentNodeId":"mac-1","placement":"device","platform":"darwin","capabilities":["desktop.ui"],"trustLevel":"trusted"}`,
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(payload))
		response := httptest.NewRecorder()
		server.Routes().ServeHTTP(response, request)
		if response.Code != http.StatusCreated {
			t.Fatalf("register peer status %d: %s", response.Code, response.Body.String())
		}
	}

	request := httptest.NewRequest(http.MethodGet, "/api/nodes", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	var list struct {
		Nodes []NodeTopology `json:"nodes"`
	}
	if err := json.NewDecoder(response.Body).Decode(&list); err != nil {
		t.Fatalf("decode grouped nodes: %v", err)
	}
	if len(list.Nodes) != 1 || list.Nodes[0].NodeID != "mac-1" {
		t.Fatalf("expected one Mac node, got %+v", list.Nodes)
	}
	if len(list.Nodes[0].Peers) != 2 || list.Nodes[0].Peers[0].PeerRole != PeerRoleMain || list.Nodes[0].Peers[1].PeerRole != PeerRoleLink {
		t.Fatalf("expected Main and Link peers, got %+v", list.Nodes[0].Peers)
	}
}

func TestServerListsNodeControlEventsWithCursor(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"nodeId": "chrome-peer-1",
		"entityId": "entity-ada",
		"peerRole": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected node register status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sync/events", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected sync events status 200, got %d: %s", res.Code, res.Body.String())
	}

	var firstPage struct {
		Events     []ControlEvent `json:"events"`
		NextCursor string         `json:"nextCursor"`
	}
	if err := json.NewDecoder(res.Body).Decode(&firstPage); err != nil {
		t.Fatalf("decode sync event list: %v", err)
	}
	if len(firstPage.Events) != 1 {
		t.Fatalf("expected one control event, got %d", len(firstPage.Events))
	}
	if firstPage.Events[0].Kind != ControlEventNodeRegistered {
		t.Fatalf("expected NODE_REGISTERED, got %s", firstPage.Events[0].Kind)
	}
	if firstPage.Events[0].EntityID != "entity-ada" {
		t.Fatalf("expected entity entity-ada, got %s", firstPage.Events[0].EntityID)
	}
	if firstPage.NextCursor != firstPage.Events[0].ID {
		t.Fatalf("expected next cursor %s, got %s", firstPage.Events[0].ID, firstPage.NextCursor)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/nodes/chrome-peer-1", strings.NewReader(`{
		"entityId": "entity-ada",
		"peerRole": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs", "page.capture", "browser.index", "link.outbox"],
		"trustLevel": "paired",
		"syncCursor": "`+firstPage.NextCursor+`"
	}`))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected node update status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sync/events?after="+firstPage.NextCursor, nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected sync cursor status 200, got %d: %s", res.Code, res.Body.String())
	}

	var secondPage struct {
		Events []ControlEvent `json:"events"`
	}
	if err := json.NewDecoder(res.Body).Decode(&secondPage); err != nil {
		t.Fatalf("decode sync cursor list: %v", err)
	}
	if len(secondPage.Events) != 1 {
		t.Fatalf("expected one event after cursor, got %d", len(secondPage.Events))
	}
	if secondPage.Events[0].Kind != ControlEventNodeSeen {
		t.Fatalf("expected NODE_SEEN, got %s", secondPage.Events[0].Kind)
	}
	if secondPage.Events[0].ID == firstPage.Events[0].ID {
		t.Fatalf("expected distinct event id after cursor, got %s", secondPage.Events[0].ID)
	}
}

func TestServerIngestsTrustedSyncEventsAndDeduplicates(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"nodeId": "sync-node-1",
		"entityId": "entity-ada",
		"peerRole": "sync",
		"placement": "remote",
		"platform": "sync-provider",
		"capabilities": ["sync.storeForward", "sync.deliveryRetry"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected sync node register status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/sync/events", strings.NewReader(`{
		"sourceNodeId": "sync-node-1",
		"events": [{
			"id": "remote-evt-1",
			"entityId": "entity-ada",
			"nodeId": "sync-node-1",
			"kind": "NODE_SEEN",
			"payload": {"presence": "online"},
			"occurredAt": "2026-07-13T00:00:00Z"
		}]
	}`))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected sync ingest status 201, got %d: %s", res.Code, res.Body.String())
	}

	var result SyncEventBatchResult
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		t.Fatalf("decode sync ingest result: %v", err)
	}
	if len(result.Ingested) != 1 {
		t.Fatalf("expected one ingested event, got %d", len(result.Ingested))
	}
	if len(result.Duplicates) != 0 {
		t.Fatalf("expected no duplicates, got %v", result.Duplicates)
	}
	if result.Ingested[0].ID == "remote-evt-1" {
		t.Fatalf("expected ingested event to receive local id, got %s", result.Ingested[0].ID)
	}
	if result.Ingested[0].SourceNodeID != "sync-node-1" {
		t.Fatalf("expected source node sync-node-1, got %s", result.Ingested[0].SourceNodeID)
	}
	if result.Ingested[0].SourceEventID != "remote-evt-1" {
		t.Fatalf("expected source event remote-evt-1, got %s", result.Ingested[0].SourceEventID)
	}

	node, ok := store.GetNode("sync-node-1")
	if !ok {
		t.Fatal("expected sync node to exist")
	}
	if node.SyncCursor != "remote-evt-1" {
		t.Fatalf("expected sync cursor remote-evt-1, got %s", node.SyncCursor)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/sync/events", strings.NewReader(`{
		"sourceNodeId": "sync-node-1",
		"events": [{
			"id": "remote-evt-1",
			"entityId": "entity-ada",
			"nodeId": "sync-node-1",
			"kind": "NODE_SEEN",
			"payload": {"presence": "online"},
			"occurredAt": "2026-07-13T00:00:00Z"
		}]
	}`))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected duplicate sync ingest status 201, got %d: %s", res.Code, res.Body.String())
	}
	if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
		t.Fatalf("decode duplicate sync ingest result: %v", err)
	}
	if len(result.Ingested) != 0 {
		t.Fatalf("expected no ingested duplicates, got %d", len(result.Ingested))
	}
	if len(result.Duplicates) != 1 || result.Duplicates[0] != "remote-evt-1" {
		t.Fatalf("expected duplicate remote-evt-1, got %v", result.Duplicates)
	}

	events := store.ListControlEvents("", 10)
	if len(events) != 2 {
		t.Fatalf("expected register event plus one ingested event, got %d", len(events))
	}
}

func TestServerRejectsUntrustedSyncEventSource(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"nodeId": "link-node-1",
		"entityId": "entity-ada",
		"peerRole": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context"],
		"trustLevel": "untrusted"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected untrusted node register status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/sync/events", strings.NewReader(`{
		"sourceNodeId": "link-node-1",
		"events": [{
			"id": "remote-evt-1",
			"entityId": "entity-ada",
			"kind": "NODE_SEEN",
			"occurredAt": "2026-07-13T00:00:00Z"
		}]
	}`))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("expected untrusted sync ingest status 403, got %d: %s", res.Code, res.Body.String())
	}
}

func TestPersistentStoreRestoresNodesAndControlEvents(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "nested", "state.json")

	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"nodeId": "chrome-peer-1",
		"entityId": "entity-ada",
		"peerRole": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected node register status 201, got %d: %s", res.Code, res.Body.String())
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("expected state file at %s: %v", statePath, err)
	}

	restoredStore, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	restoredServer := NewServer(HostDesktop, catalog, restoredStore, NewSupervisor(root, HostDesktop, restoredStore, &fakeRunner{}))

	req = httptest.NewRequest(http.MethodGet, "/api/nodes/chrome-peer-1", nil)
	res = httptest.NewRecorder()
	restoredServer.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected restored node status 200, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sync/events", nil)
	res = httptest.NewRecorder()
	restoredServer.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected restored sync events status 200, got %d: %s", res.Code, res.Body.String())
	}

	var firstPage struct {
		Events     []ControlEvent `json:"events"`
		NextCursor string         `json:"nextCursor"`
	}
	if err := json.NewDecoder(res.Body).Decode(&firstPage); err != nil {
		t.Fatalf("decode restored sync events: %v", err)
	}
	if len(firstPage.Events) != 1 {
		t.Fatalf("expected one restored sync event, got %d", len(firstPage.Events))
	}
	if firstPage.Events[0].ID != "ctl_000000000001" {
		t.Fatalf("expected first control event id ctl_000000000001, got %s", firstPage.Events[0].ID)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/nodes/chrome-peer-1", strings.NewReader(`{
		"entityId": "entity-ada",
		"peerRole": "link",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context", "browser.tabs", "page.capture", "browser.index", "link.outbox"],
		"trustLevel": "paired"
	}`))
	res = httptest.NewRecorder()
	restoredServer.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected restored node update status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sync/events?after="+firstPage.NextCursor, nil)
	res = httptest.NewRecorder()
	restoredServer.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected post-restore sync status 200, got %d: %s", res.Code, res.Body.String())
	}

	var secondPage struct {
		Events []ControlEvent `json:"events"`
	}
	if err := json.NewDecoder(res.Body).Decode(&secondPage); err != nil {
		t.Fatalf("decode post-restore sync events: %v", err)
	}
	if len(secondPage.Events) != 1 {
		t.Fatalf("expected one post-restore sync event, got %d", len(secondPage.Events))
	}
	if secondPage.Events[0].ID != "ctl_000000000002" {
		t.Fatalf("expected second control event id ctl_000000000002, got %s", secondPage.Events[0].ID)
	}
	if secondPage.Events[0].Kind != ControlEventNodeSeen {
		t.Fatalf("expected restored update to emit NODE_SEEN, got %s", secondPage.Events[0].Kind)
	}
}

func TestPersistentStoreRestoresIngestedSyncEvents(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")

	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"nodeId": "sync-node-1",
		"entityId": "entity-ada",
		"peerRole": "sync",
		"placement": "remote",
		"platform": "sync-provider",
		"capabilities": ["sync.storeForward"],
		"trustLevel": "trusted"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected sync node register status 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/sync/events", strings.NewReader(`{
		"sourceNodeId": "sync-node-1",
		"cursor": "remote-evt-9",
		"events": [{
			"id": "remote-evt-9",
			"entityId": "entity-ada",
			"kind": "NODE_SEEN",
			"payload": {"delivery": "queued"},
			"occurredAt": "2026-07-13T00:00:00Z"
		}]
	}`))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected sync ingest status 201, got %d: %s", res.Code, res.Body.String())
	}

	restoredStore, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	node, ok := restoredStore.GetNode("sync-node-1")
	if !ok {
		t.Fatal("expected sync node to restore")
	}
	if node.SyncCursor != "remote-evt-9" {
		t.Fatalf("expected restored sync cursor remote-evt-9, got %s", node.SyncCursor)
	}

	events := restoredStore.ListControlEvents("", 10)
	if len(events) != 2 {
		t.Fatalf("expected register event plus restored ingested event, got %d", len(events))
	}
	ingested := events[1]
	if ingested.SourceNodeID != "sync-node-1" {
		t.Fatalf("expected restored source node sync-node-1, got %s", ingested.SourceNodeID)
	}
	if ingested.SourceEventID != "remote-evt-9" {
		t.Fatalf("expected restored source event remote-evt-9, got %s", ingested.SourceEventID)
	}
}

func TestPersistentStoreRejectsCorruptState(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(statePath, []byte(`{"version":`), 0o644); err != nil {
		t.Fatalf("write corrupt state: %v", err)
	}

	_, err = NewPersistentStore(HostDesktop, catalog, statePath)
	if err == nil {
		t.Fatal("expected corrupt state to fail")
	}
	if !strings.Contains(err.Error(), "decode xallet runtime state") {
		t.Fatalf("expected decode error, got %v", err)
	}
}

func TestServerAcceptsNodePeerTopology(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	tests := []struct {
		name         string
		nodeID       string
		nodeKind     NodeKind
		peerRole     PeerRole
		placement    NodePlacement
		platform     string
		capabilities string
	}{
		{
			name:         "main",
			nodeID:       "macos-host-1",
			nodeKind:     NodeKindHost,
			peerRole:     PeerRoleMain,
			placement:    NodePlacementDevice,
			platform:     "macos",
			capabilities: `"core.runtime", "load.supervision"`,
		},
		{
			name:         "link",
			nodeID:       "chrome-link-1",
			peerRole:     PeerRoleLink,
			placement:    NodePlacementDevice,
			platform:     "chrome",
			capabilities: `"browser.context", "link.outbox"`,
		},
		{
			name:         "sync",
			nodeID:       "provider-sync-1",
			nodeKind:     NodeKindGuest,
			peerRole:     PeerRoleSync,
			placement:    NodePlacementRemote,
			platform:     "sync-provider",
			capabilities: `"sync.storeForward", "sync.deliveryRetry"`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
				"nodeId": "`+test.nodeID+`",
				"entityId": "entity-ada",
				"nodeKind": "`+string(test.nodeKind)+`",
				"peerRole": "`+string(test.peerRole)+`",
				"placement": "`+string(test.placement)+`",
				"platform": "`+test.platform+`",
				"capabilities": [`+test.capabilities+`],
				"trustLevel": "paired"
			}`))
			res := httptest.NewRecorder()
			server.Routes().ServeHTTP(res, req)

			if res.Code != http.StatusCreated {
				t.Fatalf("expected %s peer status 201, got %d: %s", test.peerRole, res.Code, res.Body.String())
			}

			var node NodeRecord
			if err := json.NewDecoder(res.Body).Decode(&node); err != nil {
				t.Fatalf("decode %s peer response: %v", test.peerRole, err)
			}
			if node.NodeKind != test.nodeKind || node.PeerRole != test.peerRole {
				t.Fatalf("expected topology %s/%s, got %s/%s", test.nodeKind, test.peerRole, node.NodeKind, node.PeerRole)
			}
			if node.Placement != test.placement {
				t.Fatalf("expected placement %s, got %s", test.placement, node.Placement)
			}
		})
	}
}

func TestServerRejectsInvalidNode(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"entityId": "entity-ada",
		"peerRole": "main",
		"placement": "device",
		"platform": "chrome",
		"trustLevel": "root"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid node status 400, got %d", res.Code)
	}
}

func TestServerRejectsPeerRoleForNewNode(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"entityId": "entity-ada",
		"role": "peer",
		"placement": "device",
		"platform": "chrome",
		"capabilities": ["browser.context"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected peer role status 400, got %d", res.Code)
	}
}

func TestServerRejectsBrowserPlacementForNewNode(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{
		"entityId": "entity-ada",
		"peerRole": "link",
		"placement": "browser",
		"platform": "chrome",
		"capabilities": ["browser.context"],
		"trustLevel": "paired"
	}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected browser placement status 400, got %d", res.Code)
	}
}

func writeTestRegistry(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	dir := filepath.Join(root, "infra", "registry", "services")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir registry: %v", err)
	}

	writeManifest(t, dir, "telegram-headless.xallet.yaml", `{
  "id": "telegram-headless",
  "name": "Telegram Headless",
  "version": "0.1.0",
  "summary": "Local Telegram adapter for tests.",
  "category": "messaging",
  "capabilities": ["oci-container", "account-session"],
  "runners": {
    "local": {
      "driver": "oci",
      "implementation": "xallet.io/oci-manager",
      "image": "ghcr.io/xallet/telegram-bot-api:latest",
      "engine": {"pin": "docker"}
    }
  }
}`)
	writeManifest(t, dir, "whatsapp-headless.xallet.yaml", `{
  "id": "whatsapp-headless",
  "name": "WhatsApp Headless",
  "version": "0.1.0",
  "summary": "Local WhatsApp adapter for tests.",
  "category": "messaging",
  "capabilities": ["oci-container", "account-session"],
  "runners": {
    "local": {
      "driver": "oci",
      "implementation": "xallet.io/oci-manager",
      "image": "aldinokemal2104/go-whatsapp-web-multidevice:latest",
      "engine": {"pin": "docker"}
    }
  }
}`)
	writeManifest(t, dir, "render-webhook.xallet.yaml", `{
  "id": "render-webhook",
  "name": "Render Webhook",
  "version": "0.1.0",
  "summary": "Dynamic provider target for tests.",
  "category": "bot",
  "capabilities": ["serverless"],
  "runners": {
    "render": {
      "driver": "deploy-command",
      "implementation": "xallet.io/render",
      "action": "deploy",
      "cwd": "loads/render-webhook",
      "binary": "render",
      "args": ["deploy"],
      "command": "render deploy"
    }
  }
}`)

	return root
}

func writeManifest(t *testing.T, dir string, name string, payload string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(payload), 0o644); err != nil {
		t.Fatalf("write manifest %s: %v", name, err)
	}
}

func containsHost(hosts []HostKind, target HostKind) bool {
	for _, host := range hosts {
		if host == target {
			return true
		}
	}
	return false
}

func containsPeerRole(roles []PeerRole, target PeerRole) bool {
	for _, role := range roles {
		if role == target {
			return true
		}
	}
	return false
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

type testNodeKey struct {
	publicKey  string
	privateKey ed25519.PrivateKey
}

func newTestNodeKey(t *testing.T) testNodeKey {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate test node key: %v", err)
	}
	return testNodeKey{
		publicKey:  base64.RawStdEncoding.EncodeToString(publicKey),
		privateKey: privateKey,
	}
}

func signedPairingClaim(t *testing.T, token string, key testNodeKey, node NodeRecordInput) PairingClaimInput {
	t.Helper()
	node.PublicKey = key.publicKey
	signature := ed25519.Sign(key.privateKey, []byte(pairingClaimSigningPayload(token, node)))
	return PairingClaimInput{
		Token:     token,
		Node:      node,
		Signature: base64.RawStdEncoding.EncodeToString(signature),
	}
}

func TestServerVMSnapshotEndpoints(t *testing.T) {
	load := Manifest{
		ID:        "44444444-4444-4444-8444-444444444444",
		ServiceID: "vm-snap-test",
		Name:      "VM Snap Test",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:       DriverVirtualMachine,
					Hypervisor: HypervisorQEMU,
					Image:      "xallet-vm/ubuntu:24.04",
					Disk:       "40G",
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	runner := &fakeRunner{}
	supervisor := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, runner)
	server := NewServer(HostDesktop, catalog, store, supervisor)
	base := "/api/loads/" + load.ID + "/vm-snapshots"

	req := httptest.NewRequest(http.MethodPost, base, strings.NewReader(`{"name":"baseline"}`))
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected snapshot create 201, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, base, nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected snapshot list 200, got %d", res.Code)
	}

	req = httptest.NewRequest(http.MethodPost, base+"/baseline", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected snapshot restore 200, got %d: %s", res.Code, res.Body.String())
	}
}
