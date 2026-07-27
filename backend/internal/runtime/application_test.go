package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type staticEngineProbe struct {
	inventory EngineInventory
}

func (p staticEngineProbe) ID() EngineID { return p.inventory.EngineID }

func (p staticEngineProbe) Probe(context.Context) EngineInventory {
	inventory := cloneEngineInventory(p.inventory)
	inventory.ObservedAt = time.Now().UTC()
	return inventory
}

func TestApplicationPlannerPlacesServicesAcrossEngines(t *testing.T) {
	spec := testFederatedApplicationSpec()
	plan, err := (ApplicationPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("plan application: %v", err)
	}
	if len(plan.Services) != 3 {
		t.Fatalf("expected three planned services, got %d", len(plan.Services))
	}
	if plan.Services[0].ServiceID != "api" || plan.Services[0].EngineID != EngineDocker {
		t.Fatalf("expected api on docker, got %+v", plan.Services[0])
	}
	if plan.Services[1].ServiceID != "database" || plan.Services[1].EngineID != EngineAppleContainer {
		t.Fatalf("expected database on apple-container, got %+v", plan.Services[1])
	}
	if plan.Services[2].ServiceID != "worker" || plan.Services[2].EngineID != EnginePodman {
		t.Fatalf("expected worker on podman, got %+v", plan.Services[2])
	}
	if plan.Services[0].Endpoints[0].Hostname != "api.dev.mixed-runtime-demo.xallet" {
		t.Fatalf("unexpected api hostname %q", plan.Services[0].Endpoints[0].Hostname)
	}
	if !strings.HasPrefix(plan.Fingerprint, "sha256:") {
		t.Fatalf("expected plan fingerprint, got %q", plan.Fingerprint)
	}

	replanned, err := (ApplicationPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("replan application: %v", err)
	}
	if replanned.Fingerprint != plan.Fingerprint {
		t.Fatalf("expected deterministic fingerprint\nfirst:  %s\nsecond: %s", plan.Fingerprint, replanned.Fingerprint)
	}
}

func TestApplicationPlannerRejectsUnavailablePinnedEngine(t *testing.T) {
	spec := testFederatedApplicationSpec()
	_, err := (ApplicationPlanner{}).Plan(spec, testEngineInventories()[:2])
	if err == nil || !strings.Contains(err.Error(), "pinned engine apple-container is unavailable") {
		t.Fatalf("expected unavailable pinned engine error, got %v", err)
	}
}

func TestApplicationPlannerRejectsMissingCapability(t *testing.T) {
	spec := testFederatedApplicationSpec()
	api := spec.Services["api"]
	api.Extension.Engine.Require = append(api.Extension.Engine.Require, "network.magic")
	spec.Services["api"] = api

	_, err := (ApplicationPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "network.magic") {
		t.Fatalf("expected missing capability error, got %v", err)
	}
}

func TestApplicationAPICreatesAndListsPersistedPlan(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	statePath := filepath.Join(t.TempDir(), "state.json")
	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))
	server.engines = testEngineRegistry()

	body := bytes.NewBuffer(nil)
	if err := json.NewEncoder(body).Encode(testFederatedApplicationSpec()); err != nil {
		t.Fatalf("encode application: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/applications", body)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusCreated {
		t.Fatalf("expected create status 201, got %d: %s", res.Code, res.Body.String())
	}

	var created ApplicationRecord
	if err := json.NewDecoder(res.Body).Decode(&created); err != nil {
		t.Fatalf("decode created application: %v", err)
	}
	if created.ID != "mixed-runtime-demo" || created.Revision != 1 {
		t.Fatalf("unexpected created application %+v", created)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/applications/mixed-runtime-demo", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected get status 200, got %d: %s", res.Code, res.Body.String())
	}

	restored, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	record, err := restored.GetApplication("mixed-runtime-demo")
	if err != nil {
		t.Fatalf("get restored application: %v", err)
	}
	if record.Plan.Fingerprint != created.Plan.Fingerprint {
		t.Fatalf("expected restored fingerprint %s, got %s", created.Plan.Fingerprint, record.Plan.Fingerprint)
	}
}

func TestApplicationPlanAPIRejectsUnknownFields(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))
	server.engines = testEngineRegistry()

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/applications/plan",
		strings.NewReader(`{"name":"demo","services":{},"surprise":true}`),
	)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("expected strict decode status 400, got %d: %s", res.Code, res.Body.String())
	}
}

func TestApplicationLifecycleAPI(t *testing.T) {
	store, controller, _ := testApplicationController(t, nil)
	catalog := NewCatalog(nil)
	server := NewServer(
		HostDesktop,
		catalog,
		store,
		NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}),
	)
	server.SetContainerEngines(controller.engines)

	req := httptest.NewRequest(http.MethodPost, "/api/applications/mixed-runtime-demo/up", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("expected up status 200, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/applications/mixed-runtime-demo/instances", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"running"`) {
		t.Fatalf("expected running instances response, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/applications/mixed-runtime-demo/logs/api?tail=25", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"logs":"docker logs"`) {
		t.Fatalf("expected logs response, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/applications/mixed-runtime-demo/down", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"stopped"`) {
		t.Fatalf("expected stopped response, got %d: %s", res.Code, res.Body.String())
	}
}

func testFederatedApplicationSpec() ApplicationSpec {
	return ApplicationSpec{
		Name: "mixed-runtime-demo",
		Extension: ApplicationExtension{
			Mode:   "strict",
			Domain: "dev.mixed-runtime-demo.xallet",
		},
		Services: map[string]ApplicationService{
			"api": {
				Image:    "ghcr.io/example/api:1.4.0",
				Platform: "linux/arm64",
				DependsOn: map[string]Dependency{
					"database": {Condition: "service_healthy"},
				},
				Extension: ApplicationServiceExtension{
					Engine: EnginePlacement{
						Prefer:  []EngineID{EngineDocker, EnginePodman},
						Require: []string{"network.tcp"},
					},
					Endpoints: map[string]EndpointSpec{
						"http": {Target: 8080, Protocol: "http", Visibility: "application"},
					},
				},
			},
			"worker": {
				Image:    "ghcr.io/example/worker:1.4.0",
				Platform: "linux/arm64",
				Extension: ApplicationServiceExtension{
					Engine: EnginePlacement{
						Prefer:  []EngineID{EnginePodman},
						Avoid:   []EngineID{EngineDocker},
						Require: []string{"network.tcp"},
					},
				},
			},
			"database": {
				Image:    "postgres:18",
				Platform: "linux/arm64",
				Extension: ApplicationServiceExtension{
					Engine: EnginePlacement{
						Pin:     EngineAppleContainer,
						Require: []string{"network.tcp", "volume.named"},
					},
					Endpoints: map[string]EndpointSpec{
						"postgres": {Target: 5432, Protocol: "tcp", Visibility: "application"},
					},
				},
			},
		},
	}
}

func testEngineInventories() []EngineInventory {
	capabilities := []string{
		"health.exec",
		"image.oci",
		"network.tcp",
		"network.udp",
		"platform.linux.arm64",
		"secret.env",
		"volume.bind",
		"volume.named",
	}
	return []EngineInventory{
		{EngineID: EngineDocker, Available: true, Platform: "linux/arm64", Capabilities: capabilities},
		{EngineID: EnginePodman, Available: true, Platform: "linux/arm64", Capabilities: capabilities},
		{EngineID: EngineAppleContainer, Available: true, Platform: "linux/arm64", Capabilities: capabilities},
	}
}

func testEngineRegistry() *EngineRegistry {
	inventories := testEngineInventories()
	probes := make([]EngineProbe, 0, len(inventories))
	for _, inventory := range inventories {
		probes = append(probes, staticEngineProbe{inventory: inventory})
	}
	return NewEngineRegistry(probes...)
}
