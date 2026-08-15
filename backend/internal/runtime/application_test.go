package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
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
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("plan application: %v", err)
	}
	if len(plan.Pockets) != 3 {
		t.Fatalf("expected three planned pockets, got %d", len(plan.Pockets))
	}
	if len(plan.Items) != 3 {
		t.Fatalf("expected three planned services, got %d", len(plan.Items))
	}
	if plan.Items[0].ItemID != "api" || plan.Items[0].EngineID != EngineDocker {
		t.Fatalf("expected api on docker, got %+v", plan.Items[0])
	}
	if plan.Items[1].ItemID != "database" || plan.Items[1].EngineID != EngineAppleContainer {
		t.Fatalf("expected database on apple-container, got %+v", plan.Items[1])
	}
	if plan.Items[2].ItemID != "worker" || plan.Items[2].EngineID != EnginePodman {
		t.Fatalf("expected worker on podman, got %+v", plan.Items[2])
	}
	if plan.Items[0].Endpoints[0].Hostname != "api.dev.mixed-runtime-demo.xt" {
		t.Fatalf("unexpected api hostname %q", plan.Items[0].Endpoints[0].Hostname)
	}
	if !strings.HasPrefix(plan.Fingerprint, "sha256:") {
		t.Fatalf("expected plan fingerprint, got %q", plan.Fingerprint)
	}

	replanned, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("replan application: %v", err)
	}
	if replanned.Fingerprint != plan.Fingerprint {
		t.Fatalf("expected deterministic fingerprint\nfirst:  %s\nsecond: %s", plan.Fingerprint, replanned.Fingerprint)
	}
}

func TestApplicationPlannerGroupsServicesByPocket(t *testing.T) {
	spec := PocketSpec{
		Name: "pocket-demo",
		Items: map[string]PocketItem{
			"api": {
				Image:     "ghcr.io/example/api:1.4.0",
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}, Pocket: "ui-stack"},
			},
			"worker": {
				Image:     "ghcr.io/example/worker:1.4.0",
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}, Pocket: "ui-stack"},
			},
			"cron": {
				Image:     "ghcr.io/example/cron:1.4.0",
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EnginePodman}},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("plan pockets: %v", err)
	}
	if len(plan.Pockets) != 2 {
		t.Fatalf("expected two planned pockets, got %d", len(plan.Pockets))
	}

	pocketsByService := make(map[string]string)
	for _, service := range plan.Items {
		pocketsByService[service.ItemID] = service.PocketID
	}
	if pocketsByService["api"] == "" || pocketsByService["worker"] == "" || pocketsByService["cron"] == "" {
		t.Fatalf("expected each service to get a pocket id: %#v", pocketsByService)
	}
	if pocketsByService["api"] != pocketsByService["worker"] {
		t.Fatalf("expected api and worker to be colocated in one pocket: %#v", pocketsByService)
	}
	if pocketsByService["api"] == pocketsByService["cron"] {
		t.Fatalf("expected cron to have a separate pocket from ui-stack services: %#v", pocketsByService)
	}
	if _, err := uuid.Parse(pocketsByService["api"]); err != nil {
		t.Fatalf("expected api pocket id to be UUID: %q", pocketsByService["api"])
	}

	var grouped []PlannedPocket
	for _, pocket := range plan.Pockets {
		if len(pocket.ItemIDs) == 0 {
			t.Fatalf("expected pocket %s to have at least one service", pocket.PocketID)
		}
		if containsString(pocket.ItemIDs, "api") && containsString(pocket.ItemIDs, "worker") {
			grouped = append(grouped, pocket)
		}
	}
	if len(grouped) != 1 || len(grouped[0].ItemIDs) != 2 {
		t.Fatalf("expected one shared ui-stack pocket with api and worker, got %#v", grouped)
	}

	serviceIDs := append([]string(nil), grouped[0].ItemIDs...)
	sort.Strings(serviceIDs)
	if serviceIDs[0] != "api" || serviceIDs[1] != "worker" {
		t.Fatalf("expected pocket service list to be api + worker, got %v", serviceIDs)
	}
}

func TestApplicationPlannerRejectsExplicitPocketWithMixedEngines(t *testing.T) {
	spec := PocketSpec{
		Name: "mixed-pocket-demo",
		Items: map[string]PocketItem{
			"api": {
				Image:     "ghcr.io/example/api:1.4.0",
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}, Pocket: "ui-stack"},
			},
			"worker": {
				Image:     "ghcr.io/example/worker:1.4.0",
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EnginePodman}, Pocket: "ui-stack"},
			},
		},
	}
	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "services in pocket") {
		t.Fatalf("expected mixed-engine pocket error, got %v", err)
	}
}

func TestApplicationPlannerRejectsExplicitPocketWithReplicas(t *testing.T) {
	spec := PocketSpec{
		Name: "replica-pocket-demo",
		Items: map[string]PocketItem{
			"api": {
				Image:     "ghcr.io/example/api:1.4.0",
				Replicas:  2,
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}, Pocket: "ui-stack"},
			},
			"worker": {
				Image:     "ghcr.io/example/worker:1.4.0",
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}, Pocket: "ui-stack"},
			},
		},
	}
	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "replica 1") {
		t.Fatalf("expected explicit pocket replica error, got %v", err)
	}
}

func TestApplicationPlannerRejectsUnavailablePinnedEngine(t *testing.T) {
	spec := testFederatedApplicationSpec()
	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories()[:2])
	if err == nil || !strings.Contains(err.Error(), "pinned engine apple-container is unavailable") {
		t.Fatalf("expected unavailable pinned engine error, got %v", err)
	}
}

func TestApplicationPlannerRejectsNonXTDomain(t *testing.T) {
	spec := testFederatedApplicationSpec()
	spec.Extension.Domain = "dev.mixed-runtime-demo.xallet"
	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "lowercase .xt domain") {
		t.Fatalf("expected .xt domain validation error, got %v", err)
	}
}

func TestApplicationPlannerRejectsMissingCapability(t *testing.T) {
	spec := testFederatedApplicationSpec()
	api := spec.Items["api"]
	api.Extension.Engine.Require = append(api.Extension.Engine.Require, "network.magic")
	spec.Items["api"] = api

	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "network.magic") {
		t.Fatalf("expected missing capability error, got %v", err)
	}
}

func TestApplicationPlannerRejectsNamedVolumeAcrossEngines(t *testing.T) {
	spec := testFederatedApplicationSpec()
	api := spec.Items["api"]
	api.Volumes = []VolumeSpec{{Source: "shared-data", Target: "/data"}}
	spec.Items["api"] = api
	worker := spec.Items["worker"]
	worker.Volumes = []VolumeSpec{{Source: "shared-data", Target: "/data"}}
	spec.Items["worker"] = worker

	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "named volumes are engine-local") {
		t.Fatalf("expected cross-engine named-volume error, got %v", err)
	}
}

func TestApplicationPlannerAllowsBindVolumeAcrossEngines(t *testing.T) {
	spec := testFederatedApplicationSpec()
	api := spec.Items["api"]
	api.Volumes = []VolumeSpec{{Source: "shared/data", Target: "/data", Type: "bind"}}
	spec.Items["api"] = api
	worker := spec.Items["worker"]
	worker.Volumes = []VolumeSpec{{Source: "shared/data", Target: "/data", Type: "bind"}}
	spec.Items["worker"] = worker

	if _, err := (PocketPlanner{}).Plan(spec, testEngineInventories()); err != nil {
		t.Fatalf("plan cross-engine bind volume: %v", err)
	}
}

func TestApplicationPlannerPlansXalletVolumeAcrossEngines(t *testing.T) {
	spec := testFederatedApplicationSpec()
	spec.Volumes = map[string]PocketVolumeSpec{
		"shared-data": {Driver: "xallet-local", Scope: "host", Access: "shared", Lifecycle: "retain"},
	}
	api := spec.Items["api"]
	api.Mounts = []PocketVolumeMount{{Volume: "shared-data", Target: "/data"}}
	spec.Items["api"] = api
	worker := spec.Items["worker"]
	worker.Mounts = []PocketVolumeMount{{Volume: "shared-data", Target: "/data"}}
	spec.Items["worker"] = worker

	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatalf("plan Xallet volume: %v", err)
	}
	if len(plan.Volumes) != 1 || len(plan.Volumes[0].Mounts) != 2 {
		t.Fatalf("unexpected volume plan %+v", plan.Volumes)
	}
	if plan.Volumes[0].ID != "shared-data" || plan.Volumes[0].Scope != "host" {
		t.Fatalf("unexpected planned volume %+v", plan.Volumes[0])
	}
}

func TestApplicationPlannerRejectsEngineLocalLogicalVolumeAcrossEngines(t *testing.T) {
	spec := testFederatedApplicationSpec()
	spec.Volumes = map[string]PocketVolumeSpec{
		"shared-data": {Driver: "engine-local", Scope: "engine", Access: "shared"},
	}
	api := spec.Items["api"]
	api.Mounts = []PocketVolumeMount{{Volume: "shared-data", Target: "/data"}}
	spec.Items["api"] = api
	worker := spec.Items["worker"]
	worker.Mounts = []PocketVolumeMount{{Volume: "shared-data", Target: "/data"}}
	spec.Items["worker"] = worker

	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "engine-local") {
		t.Fatalf("expected engine-local volume placement error, got %v", err)
	}
}

func TestApplicationPlannerEnforcesVolumeAccessModes(t *testing.T) {
	spec := testFederatedApplicationSpec()
	spec.Volumes = map[string]PocketVolumeSpec{
		"reference-data": {Access: "read-only-many"},
	}
	api := spec.Items["api"]
	api.Mounts = []PocketVolumeMount{{Volume: "reference-data", Target: "/data"}}
	spec.Items["api"] = api

	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "read-only-many") {
		t.Fatalf("expected read-only-many validation error, got %v", err)
	}
}

func TestApplicationStoreGeneratesAndPreservesVolumeUUID(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	spec := PocketSpec{
		Name: "volume-identity",
		Volumes: map[string]PocketVolumeSpec{
			"data": {Driver: "xallet-local"},
		},
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1", Mounts: []PocketVolumeMount{{Volume: "data", Target: "/data"}},
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.SavePocket(spec, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Volumes) != 1 || first.Volumes[0].ID == "" || first.Volumes[0].ID == "data" {
		t.Fatalf("expected a generated internal volume UUID, got %+v", first.Volumes)
	}
	second, err := store.SavePocket(spec, plan)
	if err != nil {
		t.Fatal(err)
	}
	if second.Volumes[0].ID != first.Volumes[0].ID {
		t.Fatalf("volume UUID changed from %s to %s", first.Volumes[0].ID, second.Volumes[0].ID)
	}
	restoredStore, err := NewPersistentStore(HostDesktop, NewCatalog(nil), statePath)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := restoredStore.GetPocketRuntime(spec.Name)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Volumes[0].ID != first.Volumes[0].ID {
		t.Fatalf("volume UUID was not durable: got %s, want %s", restored.Volumes[0].ID, first.Volumes[0].ID)
	}
}

func TestApplicationVolumeAPIUsesInternalUUID(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	server := NewServer(HostDesktop, NewCatalog(nil), store, NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{}))
	spec := PocketSpec{
		Name:    "volume-api",
		Volumes: map[string]PocketVolumeSpec{"data": {Driver: "xallet-local"}},
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1", Mounts: []PocketVolumeMount{{Volume: "data", Target: "/data"}},
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.SavePocket(spec, plan)
	if err != nil {
		t.Fatal(err)
	}
	volumeID := record.Volumes[0].ID

	request := httptest.NewRequest(http.MethodGet, "/api/volumes/"+volumeID, nil)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected volume status 200, got %d: %s", response.Code, response.Body.String())
	}
	var volume PocketVolumeView
	if err := json.NewDecoder(response.Body).Decode(&volume); err != nil {
		t.Fatal(err)
	}
	if volume.ID != volumeID || volume.ManifestID != "data" || volume.ApplicationID != spec.Name {
		t.Fatalf("unexpected volume response %+v", volume)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/applications/"+spec.Name+"/volumes", nil)
	response = httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), volumeID) {
		t.Fatalf("expected application volume inventory, got %d: %s", response.Code, response.Body.String())
	}
}

func TestApplicationPlannerBuildsCrossEngineXalletRoutes(t *testing.T) {
	spec := PocketSpec{
		Name:     "route-demo",
		Networks: map[string]NetworkSpec{"services": {Scope: "xallet"}},
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1", Networks: []string{"services"},
				Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
					Endpoints: map[string]EndpointSpec{
						"http": {Target: 8080, Published: 18080, Protocol: "http", Visibility: "application"},
					},
				},
			},
			"worker": {
				Image: "example/worker:1", Networks: []string{"services"},
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EnginePodman}},
			},
		},
	}
	plan, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Routes) != 1 {
		t.Fatalf("expected one cross-engine route, got %+v", plan.Routes)
	}
	route := plan.Routes[0]
	if route.FromService != "worker" || route.ToService != "api" ||
		route.Hostname != "api.route-demo.xt" ||
		route.URL != "http://api.route-demo.xt:18080" ||
		route.Environment != "XALLET_SERVICE_API_HTTP_URL" {
		t.Fatalf("unexpected route %+v", route)
	}
	environment := pocketRouteEnvironment(plan, "worker", map[string]string{"WORKER": "true"})
	if environment[route.Environment] != route.URL || environment["WORKER"] != "true" {
		t.Fatalf("unexpected routed environment %+v", environment)
	}
}

func TestApplicationPlannerRejectsEngineLocalNetworkAcrossEngines(t *testing.T) {
	spec := PocketSpec{
		Name:     "isolated-network-demo",
		Networks: map[string]NetworkSpec{"services": {Scope: "engine-local"}},
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1", Networks: []string{"services"},
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EngineDocker}},
			},
			"worker": {
				Image: "example/worker:1", Networks: []string{"services"},
				Extension: PocketItemExtension{Engine: EnginePlacement{Pin: EnginePodman}},
			},
		},
	}
	_, err := (PocketPlanner{}).Plan(spec, testEngineInventories())
	if err == nil || !strings.Contains(err.Error(), "spans multiple engines") {
		t.Fatalf("expected cross-engine network scope error, got %v", err)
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

	var created PocketRuntimeRecord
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
	record, err := restored.GetPocketRuntime("mixed-runtime-demo")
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

	req = httptest.NewRequest(http.MethodGet, "/api/applications/mixed-runtime-demo/loads", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"running"`) {
		t.Fatalf("expected running instances response, got %d: %s", res.Code, res.Body.String())
	}
	record, err := store.GetPocketRuntime("mixed-runtime-demo")
	if err != nil || len(record.Plan.Pockets) == 0 {
		t.Fatalf("expected application pockets after start: %v, %+v", err, record.Plan.Pockets)
	}
	pocketID := record.Plan.Pockets[0].PocketID
	pocketView, ok := store.GetPocketView(pocketID)
	if !ok || len(pocketView.Items) == 0 || len(pocketView.Loads) == 0 || len(pocketView.Items[0].LoadIDs) == 0 || pocketView.Items[0].Kind != PocketItemContainer {
		t.Fatalf("expected application service to be represented as a container Item and Load: %+v", pocketView)
	}
	if pocketView.Items[0].LoadIDs[0] != pocketView.Loads[0].LoadID || pocketView.Loads[0].ItemID != pocketView.Items[0].ID {
		t.Fatalf("expected application Item/Load linkage: %+v", pocketView)
	}
	if _, err := uuid.Parse(pocketView.Loads[0].LoadID); err != nil || pocketView.Loads[0].ApplicationID != "mixed-runtime-demo" {
		t.Fatalf("expected canonical application Load identity, load=%+v err=%v", pocketView.Loads[0], err)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/pockets/"+pocketID+"/status", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"applicationId":"mixed-runtime-demo"`) || !strings.Contains(res.Body.String(), `"status":"running"`) {
		t.Fatalf("expected running application pocket status, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/applications/mixed-runtime-demo/logs/api?tail=25", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"logs":"docker logs"`) {
		t.Fatalf("expected logs response, got %d: %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/pockets/"+pocketID+"/stop", nil)
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"status":"stopped"`) {
		t.Fatalf("expected stopped response, got %d: %s", res.Code, res.Body.String())
	}
}

func testFederatedApplicationSpec() PocketSpec {
	return PocketSpec{
		Name: "mixed-runtime-demo",
		Extension: PocketExtension{
			Mode:   "strict",
			Domain: "dev.mixed-runtime-demo.xt",
		},
		Items: map[string]PocketItem{
			"api": {
				Image:    "ghcr.io/example/api:1.4.0",
				Platform: "linux/arm64",
				DependsOn: map[string]Dependency{
					"database": {Condition: "service_healthy"},
				},
				Extension: PocketItemExtension{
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
				Extension: PocketItemExtension{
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
				Extension: PocketItemExtension{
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
		"network.user",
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
