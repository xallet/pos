package runtime

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	values, err := store.ControlPlane().ListHostRuntimeInventories()
	if err != nil || len(values) != 1 {
		t.Fatalf("list runtime inventories: values=%+v err=%v", values, err)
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

func TestPlanWorkloadPlacementUsesTrustedCompatibleHost(t *testing.T) {
	workload := Manifest{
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
	catalog := NewCatalog([]Manifest{workload})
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
	driver := workload.Hosts[HostDesktop].Driver
	placement, err := store.ControlPlane().PlanWorkloadPlacement(
		workload,
		driver,
		WorkloadPlacementInput{PreferredNodeID: inventory.NodeID},
	)
	if err != nil {
		t.Fatalf("plan workload placement: %v", err)
	}
	if placement.TargetNodeID != inventory.NodeID || placement.EngineID != EngineDocker {
		t.Fatalf("unexpected workload placement: %+v", placement)
	}
	if placement.Status != WorkloadPlacementPlanned || placement.Revision != 1 {
		t.Fatalf("unexpected placement state: %+v", placement)
	}
	if placement.LoadID != workload.ID || placement.PocketID != workload.ID {
		t.Fatalf("expected canonical load/pocket identity: %+v", placement)
	}
	saved, err := store.ControlPlane().GetWorkloadPlacement(workload.ID)
	if err != nil || saved.TargetNodeID != inventory.NodeID {
		t.Fatalf("load saved workload placement: value=%+v err=%v", saved, err)
	}
	events, _, err := store.ControlPlane().ListReplicationEvents(0, 100)
	if err != nil {
		t.Fatalf("list replication events: %v", err)
	}
	found := false
	for _, event := range events {
		if event.Kind == "WORKLOAD_PLACEMENT_UPDATED" && event.ResourceID == workload.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("expected workload placement replication event")
	}
}

func TestRemoteWorkloadCommandRequiresSignedCurrentPlacement(t *testing.T) {
	workload := Manifest{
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
	catalog := NewCatalog([]Manifest{workload})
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
	placement, err := store.ControlPlane().PlanWorkloadPlacement(
		workload,
		workload.Hosts[HostDesktop].Driver,
		WorkloadPlacementInput{},
	)
	if err != nil {
		t.Fatalf("plan workload placement: %v", err)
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
	if err := server.publishRemoteWorkloadEndpoint(store.ControlPlane(), placement.TargetNodeID); err != nil {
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
	if !capabilities["runtime.workload.control"] || !capabilities["sync.control"] {
		t.Fatalf("expected workload and replication endpoints, got %+v", endpoints)
	}
	identity, err := store.localIdentityForSigning()
	if err != nil {
		t.Fatalf("load signing identity: %v", err)
	}
	privateKey, err := base64.RawStdEncoding.DecodeString(identity.PrivateKey)
	if err != nil {
		t.Fatalf("decode private key: %v", err)
	}
	input := RemoteWorkloadCommandInput{
		SourceNodeID:      identity.NodeID,
		WorkloadID:        workload.ID,
		PlacementRevision: placement.Revision,
		DesiredStatus:     StatusRunning,
		IdempotencyKey:    "remote-command-1",
	}
	input.Signature = base64.RawStdEncoding.EncodeToString(
		ed25519.Sign(ed25519.PrivateKey(privateKey), []byte(remoteWorkloadCommandSigningPayload(input))),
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
		"/api/loads/"+workload.ID+"/desired",
		dispatchBody,
	)
	request.Header.Set("Authorization", "Bearer admin-secret")
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected remote dispatch status 202, got %d: %s", response.Code, response.Body.String())
	}
	var dispatched RemoteWorkloadCommandRecord
	if err := json.NewDecoder(response.Body).Decode(&dispatched); err != nil {
		t.Fatalf("decode dispatched command: %v", err)
	}
	if dispatched.TargetNodeID != placement.TargetNodeID || dispatched.Status != "desired-recorded" {
		t.Fatalf("unexpected dispatched command: %+v", dispatched)
	}
	if dispatched.LoadID != placement.LoadID || dispatched.PocketID != placement.PocketID {
		t.Fatalf("expected canonical remote command identity: %+v", dispatched)
	}
	state, ok := store.Get(workload.ID)
	if !ok || state.DesiredStatus != StatusRunning {
		t.Fatalf("expected remote command to enter desired-state reconciliation, got %+v", state)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, ok = store.Get(workload.ID)
	if !ok || state.Status != StatusRunning {
		t.Fatalf("expected normal OCI reconciliation to start remote workload, got %+v", state)
	}
	operationsMu.Lock()
	operationCount := len(operations)
	operationsMu.Unlock()
	if operationCount == 0 {
		t.Fatal("expected remote desired state to reach the selected OCI engine")
	}
	observations, err := store.ControlPlane().ListWorkloadObservations(workload.ID)
	if err != nil {
		t.Fatalf("list workload observations: %v", err)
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
		t.Fatalf("expected restored placed workload desired state, got %+v", state)
	}
}
