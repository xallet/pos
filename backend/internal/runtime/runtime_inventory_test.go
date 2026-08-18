package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestPublishLocalRuntimeInventoryRegistersTrustedHost(t *testing.T) {
	store, err := NewPersistentStore(
		HostDesktop,
		NewCatalog(nil),
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	inventory, err := store.ControlPlane().PublishLocalRuntimeInventory([]EngineInventory{{
		EngineID:     EngineDocker,
		Available:    true,
		Platform:     "linux/amd64",
		Capabilities: []string{"image.oci", "network.tcp"},
		ObservedAt:   time.Now().UTC(),
	}})
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	if inventory.NodeID == "" || len(inventory.Engines) != 1 {
		t.Fatalf("unexpected runtime inventory: %+v", inventory)
	}
	if inventory.Computer.Schema != computerSchema ||
		inventory.Computer.Platform != runtime.GOOS ||
		inventory.Computer.Architecture != runtime.GOARCH ||
		inventory.Computer.CPUCount < 1 ||
		inventory.Computer.ObservedAt.IsZero() {
		t.Fatalf("expected local node environment observation, got %+v", inventory.Computer)
	}
	node, ok := store.GetNode(inventory.NodeID)
	if !ok || node.TrustLevel != NodeTrustTrusted || !nodeHasRole(node, NodeRoleHost) {
		t.Fatalf("expected trusted local host node, got %+v", node)
	}
	if !containsString(node.Capabilities, "runtime.oci.docker") {
		t.Fatalf("expected docker runtime capability, got %v", node.Capabilities)
	}
	if !nodeHasRole(node, NodeRoleSync) {
		t.Fatalf("runtime host must retain sync role for peer replication: %+v", node.Roles)
	}
	if !containsRuntimeLayer(inventory.Computer.Layers, ociLayerID(EngineDocker), "oci.containers") {
		t.Fatalf("expected Docker OCI Layer in Computer graph, got %+v", inventory.Computer.Layers)
	}
	for _, manager := range inventory.Computer.Managers {
		if manager.ManagerType == "oci" {
			t.Fatalf("OCI engines must be represented as runtime Layers, got Manager %+v", manager)
		}
	}
	values, err := store.ControlPlane().ListHostRuntimeInventories()
	if err != nil || len(values) != 1 {
		t.Fatalf("list runtime inventories: values=%+v err=%v", values, err)
	}
	if values[0].Computer.Schema != computerSchema || values[0].Computer.Architecture != runtime.GOARCH {
		t.Fatalf("expected persisted node environment, got %+v", values[0].Computer)
	}
	events, _, err := store.ControlPlane().ListReplicationEvents(0, 100)
	if err != nil {
		t.Fatalf("list replication events: %v", err)
	}
	found := false
	for _, event := range events {
		if event.Kind == "HOST_RUNTIME_INVENTORY_UPDATED" && event.ResourceID == inventory.NodeID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected runtime inventory replication event")
	}
}

func TestComputerOCILayersExposeEngineIdentity(t *testing.T) {
	now := time.Now().UTC()
	layers := computerOCILayers([]EngineInventory{
		{EngineID: EnginePodman, Available: true, Version: "5.4.0", Capabilities: []string{"image.oci"}, ObservedAt: now},
		{EngineID: EngineDocker, Available: false, Error: "not installed", ObservedAt: now},
	}, now)
	if len(layers) != 1 || layers[0].ID != ociLayerID(EnginePodman) || layers[0].RuntimeID != EnginePodman || !containsString(layers[0].Capabilities, "oci.containers") {
		t.Fatalf("unexpected OCI Layers: %+v", layers)
	}
}

func containsRuntimeManager(values []HostRuntimeManager, id, managerType string) bool {
	for _, value := range values {
		if value.ID == id && value.ManagerType == managerType {
			return true
		}
	}
	return false
}

func containsRuntimeLayer(values []HostRuntimeLayer, id, capability string) bool {
	for _, value := range values {
		if value.ID == id && containsString(value.Capabilities, capability) {
			return true
		}
	}
	return false
}

func containsRuntimeRelation(values []HostRuntimeRelation, from, to, kind string) bool {
	for _, value := range values {
		if value.From == from && value.To == to && value.Kind == kind {
			return true
		}
	}
	return false
}

func TestComputerAPIReadsPersistedHostEnvironment(t *testing.T) {
	store, err := NewPersistentStore(
		HostDesktop,
		NewCatalog(nil),
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	inventory, err := store.ControlPlane().PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	request := httptest.NewRequest(http.MethodGet, "/api/nodes/"+inventory.NodeID+"/computer", nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected environment status 200, got %d: %s", response.Code, response.Body.String())
	}
	var environment Computer
	if err := json.Unmarshal(response.Body.Bytes(), &environment); err != nil {
		t.Fatalf("decode environment response: %v", err)
	}
	if environment.Schema != computerSchema || environment.Platform != runtime.GOOS {
		t.Fatalf("unexpected environment API response: %+v", environment)
	}
}

func TestRecordVerifiedServiceLayerPersistsPortableObservation(t *testing.T) {
	service := Manifest{ID: "service-acme", ServiceID: "xallet.host.acme-cli", Capabilities: []string{"runtime.acme-cli"}, Hosts: map[HostKind]HostTarget{
		HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverScriptedLoad, Binary: "acme"}},
	}}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{service}), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	binDir := t.TempDir()
	binary := filepath.Join(binDir, "acme")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\necho acme 1.2.3\n"), 0o755); err != nil {
		t.Fatalf("write service binary: %v", err)
	}
	t.Setenv("PATH", binDir)
	if err := control.RecordVerifiedServiceLayer(context.Background(), "xallet.host.acme-cli", []string{"runtime.acme-cli", "host.package.acme"}, "acme"); err != nil {
		t.Fatalf("record service layer: %v", err)
	}
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatalf("refresh service layer inventory: %v", err)
	}
	updated, err := control.GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatalf("get updated inventory: %v", err)
	}
	for _, layer := range updated.Layers {
		if layer.ID != "layer:service/xallet.host.acme-cli" {
			continue
		}
		if layer.Version != "acme 1.2.3" || len(layer.Capabilities) != 1 || layer.Capabilities[0] != "runtime.acme-cli" || layer.ManagerID != "" {
			t.Fatalf("unexpected service Layer observation: %+v", layer)
		}
		return
	}
	t.Fatalf("service Layer not persisted: %+v", updated.Layers)
}

func TestBrowserLinkAvailabilityAttachesToHostEnvironment(t *testing.T) {
	store, err := NewPersistentStore(
		HostDesktop,
		NewCatalog(nil),
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	inventory, err := store.ControlPlane().PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	inventory.Managers = append(inventory.Managers, HostRuntimeManager{
		Schema: "xallet.runtime.manager.v1", ID: browserManagerID("google-chrome"), Name: "Google Chrome",
		ManagerType: "browser", Capabilities: []string{"browser.runtime"}, Ownership: "observed", ObservedAt: time.Now().UTC(),
	})
	if err := store.ControlPlane().applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("record browser manager: %v", err)
	}
	if _, err := store.UpsertNode(NodeRecordInput{
		NodeID: "browser-link-1", EntityID: "entity-main", Role: NodeRoleLink,
		Placement: NodePlacementDevice, Platform: "chrome",
		Capabilities: []string{"browser.context", "browser.tabs", "browser.scripting"},
		TrustLevel:   NodeTrustPaired,
	}); err != nil {
		t.Fatalf("register browser link node: %v", err)
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	body, _ := json.Marshal(SyncEventBatchInput{
		SourceNodeID: "browser-link-1",
		Events: []ControlEvent{{
			ID: "browser-availability-1", EntityID: "entity-main", NodeID: "browser-link-1",
			Kind: ControlEventBrowserContextAvailable,
			Payload: map[string]any{
				"browser":      "chrome",
				"capabilities": []string{"browser.context", "browser.tabs", "browser.screenshot"},
			},
			OccurredAt: time.Now().UTC(),
		}},
	})
	request := httptest.NewRequest(http.MethodPost, "/api/sync/events", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("expected availability event status 201, got %d: %s", response.Code, response.Body.String())
	}
	updated, err := store.ControlPlane().GetHostRuntimeInventory(inventory.NodeID)
	if err != nil {
		t.Fatalf("read host environment: %v", err)
	}
	if len(updated.Computer.BrowserContexts) != 1 {
		t.Fatalf("expected one browser context attachment, got %+v", updated.Computer.BrowserContexts)
	}
	context := updated.Computer.BrowserContexts[0]
	if context.Browser != "google-chrome" || context.ManagerID != browserManagerID("google-chrome") || context.ComputerNodeID != inventory.NodeID || context.LinkNodeID != "browser-link-1" || context.Status != "available" ||
		len(context.Capabilities) != 2 || context.Capabilities[0] != "browser.context" || context.Capabilities[1] != "browser.tabs" {
		t.Fatalf("unexpected browser context attachment: %+v", context)
	}
}

func TestPlanLoadPlacementUsesTrustedCompatibleHost(t *testing.T) {
	load := Manifest{
		ID:        "33333333-3333-4333-8333-333333333333",
		ServiceID: "example-api",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:  DriverOCI,
					Image: "example/api:1",
					Engine: EnginePlacement{
						Pin:     EngineDocker,
						Require: []string{"image.oci"},
					},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store, err := NewPersistentStore(
		HostDesktop,
		catalog,
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	inventory, err := store.ControlPlane().PublishLocalRuntimeInventory([]EngineInventory{{
		EngineID:     EngineDocker,
		Available:    true,
		Capabilities: []string{"image.oci"},
		ObservedAt:   time.Now().UTC(),
	}})
	if err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	driver := load.Hosts[HostDesktop].Driver
	placement, err := store.ControlPlane().PlanLoadPlacement(
		load,
		driver,
		LoadPlacementInput{PreferredNodeID: inventory.NodeID},
	)
	if err != nil {
		t.Fatalf("plan load placement: %v", err)
	}
	if placement.TargetNodeID != inventory.NodeID || placement.EngineID != EngineDocker {
		t.Fatalf("unexpected load placement: %+v", placement)
	}
	if placement.Status != LoadPlacementPlanned || placement.Revision != 1 {
		t.Fatalf("unexpected placement state: %+v", placement)
	}
	if placement.LoadID != load.ID || placement.PocketID == "" || placement.PocketID == load.ID {
		t.Fatalf("expected canonical load/pocket identity: %+v", placement)
	}
	saved, err := store.ControlPlane().GetLoadPlacement(load.ID)
	if err != nil || saved.TargetNodeID != inventory.NodeID {
		t.Fatalf("load saved load placement: value=%+v err=%v", saved, err)
	}
	events, _, err := store.ControlPlane().ListReplicationEvents(0, 100)
	if err != nil {
		t.Fatalf("list replication events: %v", err)
	}
	found := false
	for _, event := range events {
		if event.Kind == "LOAD_PLACEMENT_UPDATED" && event.ResourceID == load.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected load placement replication event")
	}
}

func TestRemoteLoadCommandRequiresSignedCurrentPlacement(t *testing.T) {
	load := Manifest{
		ID:        "44444444-4444-4444-8444-444444444444",
		ServiceID: "remote-api",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:   DriverOCI,
					Image:  "example/remote-api:1",
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store, err := NewPersistentStore(
		HostDesktop,
		catalog,
		filepath.Join(t.TempDir(), ".xallet", "state.json"),
	)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("configure entity: %v", err)
	}
	runtimeInventory := EngineInventory{
		EngineID:     EngineDocker,
		Available:    true,
		Capabilities: []string{"image.oci"},
		ObservedAt:   time.Now().UTC(),
	}
	if _, err := store.ControlPlane().PublishLocalRuntimeInventory([]EngineInventory{runtimeInventory}); err != nil {
		t.Fatalf("publish runtime inventory: %v", err)
	}
	placement, err := store.ControlPlane().PlanLoadPlacement(
		load,
		load.Hosts[HostDesktop].Driver,
		LoadPlacementInput{},
	)
	if err != nil {
		t.Fatalf("plan load placement: %v", err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	var operationsMu sync.Mutex
	operations := []string{}
	supervisor.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: runtimeInventory}),
		NewContainerEngineRegistry(&fakeContainerEngine{
			id:  EngineDocker,
			mu:  &operationsMu,
			ops: &operations,
		}),
	)
	server := NewServer(HostDesktop, catalog, store, supervisor)
	if err := server.RequireAdminToken("admin-secret"); err != nil {
		t.Fatalf("require admin token: %v", err)
	}
	store.ControlPlane().client = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		response := httptest.NewRecorder()
		server.Routes().ServeHTTP(response, request)
		return response.Result(), nil
	})}
	server.SetControlAdvertiseURL("http://127.0.0.1:19090")
	if err := server.publishRemoteLoadEndpoint(store.ControlPlane(), placement.TargetNodeID); err != nil {
		t.Fatalf("publish control endpoints: %v", err)
	}
	endpoints, err := store.ControlPlane().ListEndpoints(placement.TargetNodeID)
	if err != nil {
		t.Fatalf("list advertised control endpoints: %v", err)
	}
	capabilities := map[string]bool{}
	for _, endpoint := range endpoints {
		capabilities[endpoint.Capability] = endpoint.Enabled
	}
	if !capabilities["runtime.load.control"] || !capabilities["sync.control"] {
		t.Fatalf("expected load and replication endpoints, got %+v", endpoints)
	}
	identity, err := store.localIdentityForSigning()
	if err != nil {
		t.Fatalf("load signing identity: %v", err)
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil {
		t.Fatalf("decode private key: %v", err)
	}
	input := RemoteLoadCommandInput{
		SourceNodeID:      identity.NodeID,
		LoadID:            load.ID,
		PlacementRevision: placement.Revision,
		DesiredStatus:     StatusRunning,
		IdempotencyKey:    "remote-command-1",
	}
	input.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteLoadCommandSigningPayload(input))),
	)
	body, _ := json.Marshal(input)
	request := httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected signed remote command status 202, got %d: %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected idempotent replay status 200, got %d: %s", response.Code, response.Body.String())
	}

	wrongGuest := input
	wrongGuest.GuestComputerID = "computer:guest/other-vm"
	wrongGuest.IdempotencyKey = "remote-command-wrong-guest"
	wrongGuest.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteLoadCommandSigningPayload(wrongGuest))),
	)
	body, _ = json.Marshal(wrongGuest)
	request = httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected wrong guest Computer command status 400, got %d: %s", response.Code, response.Body.String())
	}

	input.Signature = "invalid"
	body, _ = json.Marshal(input)
	request = httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected unsigned idempotent replay status 400, got %d: %s", response.Code, response.Body.String())
	}

	input.IdempotencyKey = "remote-command-invalid"
	body, _ = json.Marshal(input)
	request = httptest.NewRequest(http.MethodPost, "/api/loads", bytes.NewReader(body))
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected invalid signature status 400, got %d: %s", response.Code, response.Body.String())
	}

	dispatchBody := bytes.NewReader([]byte(`{"desiredStatus":"running"}`))
	request = httptest.NewRequest(
		http.MethodPost,
		"/api/loads/"+load.ID+"/desired",
		dispatchBody,
	)
	request.Header.Set("Authorization", "Bearer admin-secret")
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected remote dispatch status 202, got %d: %s", response.Code, response.Body.String())
	}
	var dispatched RemoteLoadCommandRecord
	if err := json.NewDecoder(response.Body).Decode(&dispatched); err != nil {
		t.Fatalf("decode dispatched command: %v", err)
	}
	if dispatched.TargetNodeID != placement.TargetNodeID || dispatched.Status != "desired-recorded" {
		t.Fatalf("unexpected dispatched command: %+v", dispatched)
	}
	if dispatched.LoadID != placement.LoadID || dispatched.PocketID != placement.PocketID || dispatched.GuestComputerID != placement.GuestComputerID {
		t.Fatalf("expected canonical remote command identity: %+v", dispatched)
	}
	state, ok := store.Get(load.ID)
	if !ok || state.DesiredStatus != StatusRunning {
		t.Fatalf("expected remote command to enter desired-state reconciliation, got %+v", state)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, ok = store.Get(load.ID)
	if !ok || state.Status != StatusRunning {
		t.Fatalf("expected normal OCI reconciliation to start remote load, got %+v", state)
	}
	operationsMu.Lock()
	operationCount := len(operations)
	operationsMu.Unlock()
	if operationCount == 0 {
		t.Fatal("expected remote desired state to reach the selected OCI engine")
	}
	observations, err := store.ControlPlane().ListLoadObservations(load.ID)
	if err != nil {
		t.Fatalf("list load observations: %v", err)
	}
	if len(observations) != 1 || observations[0].Status != StatusRunning ||
		observations[0].PlacementRevision != placement.Revision {
		t.Fatalf("expected replicated running observation, got %+v", observations)
	}
}

func TestPersistentStoreRestoresPlacedRuntimeManifest(t *testing.T) {
	definition := Manifest{
		ServiceID: "placed-api",
		Name:      "Placed API",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:   DriverOCI,
					Image:  "example/placed-api:1",
					Engine: EnginePlacement{Prefer: []EngineID{EnginePodman, EngineDocker}},
				},
			},
		},
	}
	firstCatalog := NewCatalog([]Manifest{definition})
	statePath := filepath.Join(t.TempDir(), ".xallet", "state.json")
	store, err := NewPersistentStore(HostDesktop, firstCatalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	placed := definition
	placed.ID = "55555555-5555-4555-8555-555555555555"
	target := placed.Hosts[HostDesktop]
	driver := *target.Driver
	driver.Engine = cloneEnginePlacement(driver.Engine)
	driver.Engine.Pin = EngineDocker
	driver.Engine.Prefer = nil
	target.Driver = &driver
	placed.Hosts = map[HostKind]HostTarget{HostDesktop: target}
	if _, err := store.RegisterRuntimeManifest(placed); err != nil {
		t.Fatalf("register placed runtime manifest: %v", err)
	}
	store.SetDesiredStatus(placed.ID, StatusRunning)
	if err := store.ControlPlane().Close(); err != nil {
		t.Fatalf("close first control plane: %v", err)
	}

	freshCatalog := NewCatalog([]Manifest{definition})
	restarted, err := NewPersistentStore(HostDesktop, freshCatalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	defer restarted.ControlPlane().Close()
	restored, ok := restarted.GetRuntimeManifest(placed.ID)
	if !ok || restored.ServiceID != definition.ServiceID {
		t.Fatalf("expected restored placed runtime manifest, got %+v", restored)
	}
	restoredDriver := restored.Hosts[HostDesktop].Driver
	if restoredDriver == nil || restoredDriver.Engine.Pin != EngineDocker || len(restoredDriver.Engine.Prefer) != 0 {
		t.Fatalf("expected restored engine pin, got %+v", restoredDriver)
	}
	state, ok := restarted.Get(placed.ID)
	if !ok || state.DesiredStatus != StatusRunning {
		t.Fatalf("expected restored placed load desired state, got %+v", state)
	}
}
