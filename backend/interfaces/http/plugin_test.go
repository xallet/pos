package httpinterface

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testFacade struct{}

func (testFacade) V1Handler() http.Handler { return http.NotFoundHandler() }
func (testFacade) LegacyRoutes() []Route {
	return []Route{{Pattern: "/api/test", Handler: http.NotFoundHandler()}}
}
func (testFacade) RegistryRoutes() []Route {
	return []Route{{Pattern: "/api/registry/test", Handler: http.NotFoundHandler()}}
}
func (testFacade) ControlPlaneRoutes() []Route {
	return []Route{{Pattern: "/api/entity/test", Handler: http.NotFoundHandler()}}
}
func (testFacade) RuntimeRoutes() []Route {
	return []Route{{Pattern: "/api/loads/test", Handler: http.NotFoundHandler()}}
}
func (testFacade) StorageRoutes() []Route {
	return []Route{{Pattern: "/api/volumes/test", Handler: http.NotFoundHandler()}}
}
func (testFacade) DisplayRoutes() []Route {
	return []Route{{Pattern: "/api/display/test", Handler: http.NotFoundHandler()}}
}
func (testFacade) LinkRoutes() []Route {
	return []Route{{Pattern: "/api/link/test", Handler: http.NotFoundHandler()}}
}

func TestHTTPInterfacePluginsExposeScopedRoutes(t *testing.T) {
	v1 := NewV1Plugin()
	if descriptor := v1.Descriptor(); descriptor.ID != "xallet-api-v1" || descriptor.Prefix != "/v1" {
		t.Fatalf("unexpected V1 descriptor: %+v", descriptor)
	}
	if routes := v1.Routes(testFacade{}); len(routes) != 1 || routes[0].Pattern != "/v1/" {
		t.Fatalf("unexpected V1 routes: %+v", routes)
	}
	legacy := NewLegacyPlugin()
	if descriptor := legacy.Descriptor(); descriptor.ID != "xallet-api-legacy" || descriptor.Prefix != "/api" {
		t.Fatalf("unexpected legacy descriptor: %+v", descriptor)
	}
	if routes := legacy.Routes(testFacade{}); len(routes) != 1 || routes[0].Pattern != "/api/test" {
		t.Fatalf("unexpected legacy routes: %+v", routes)
	}
	registry := NewRegistryPlugin()
	if descriptor := registry.Descriptor(); descriptor.ID != "xallet-api-registry" || descriptor.Prefix != "/api/registry" {
		t.Fatalf("unexpected registry descriptor: %+v", descriptor)
	}
	if routes := registry.Routes(testFacade{}); len(routes) != 1 || routes[0].Pattern != "/api/registry/test" {
		t.Fatalf("unexpected registry routes: %+v", routes)
	}
	controlPlane := NewControlPlanePlugin()
	if descriptor := controlPlane.Descriptor(); descriptor.ID != "xallet-api-control" || descriptor.Prefix != "/api" {
		t.Fatalf("unexpected control-plane descriptor: %+v", descriptor)
	}
	if routes := controlPlane.Routes(testFacade{}); len(routes) != 1 || routes[0].Pattern != "/api/entity/test" {
		t.Fatalf("unexpected control-plane routes: %+v", routes)
	}
	runtime := NewRuntimePlugin()
	if descriptor := runtime.Descriptor(); descriptor.ID != "xallet-api-runtime" || descriptor.Prefix != "/api" {
		t.Fatalf("unexpected runtime descriptor: %+v", descriptor)
	}
	if routes := runtime.Routes(testFacade{}); len(routes) != 1 || routes[0].Pattern != "/api/loads/test" {
		t.Fatalf("unexpected runtime routes: %+v", routes)
	}
	storage := NewStoragePlugin()
	if descriptor := storage.Descriptor(); descriptor.ID != "xallet-api-storage" || descriptor.Prefix != "/api" {
		t.Fatalf("unexpected storage descriptor: %+v", descriptor)
	}
	if routes := storage.Routes(testFacade{}); len(routes) != 1 || routes[0].Pattern != "/api/volumes/test" {
		t.Fatalf("unexpected storage routes: %+v", routes)
	}
	display := NewDisplayPlugin()
	if descriptor := display.Descriptor(); descriptor.ID != "xallet-api-display" || descriptor.Prefix != "/api/display" {
		t.Fatalf("unexpected display descriptor: %+v", descriptor)
	}
	if routes := display.Routes(testFacade{}); len(routes) != 1 || routes[0].Pattern != "/api/display/test" {
		t.Fatalf("unexpected display routes: %+v", routes)
	}
	link := NewLinkPlugin()
	if descriptor := link.Descriptor(); descriptor.ID != "xallet-api-link" || descriptor.Prefix != "/api/link" {
		t.Fatalf("unexpected Link descriptor: %+v", descriptor)
	}
	if routes := link.Routes(testFacade{}); len(routes) != 1 || routes[0].Pattern != "/api/link/test" {
		t.Fatalf("unexpected Link routes: %+v", routes)
	}
}

type compositionFacade struct{ testFacade }

func (compositionFacade) V1Composition() V1CompositionView {
	return V1CompositionView{
		ID:         "desktop",
		Configured: true,
		ActivePackages: []V1CompositionPackage{{
			ID: "xallet.io/shell", Version: "1.0.0", Trust: "local", Roles: []string{"organizer"},
		}},
	}
}

func TestV1HandlerOwnsCompositionRoute(t *testing.T) {
	routes := NewV1Plugin().Routes(compositionFacade{})
	if len(routes) != 1 {
		t.Fatalf("unexpected V1 routes: %+v", routes)
	}

	request := httptest.NewRequest(http.MethodGet, "/v1/composition", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"desktop"`) || !strings.Contains(response.Body.String(), `"xallet.io/shell"`) {
		t.Fatalf("composition route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/composition", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("composition method guard: %d %s", response.Code, response.Body.String())
	}
}

func TestV1HandlerOwnsEntryRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(testFacade{})

	request := httptest.NewRequest(http.MethodGet, "/v1", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"xallet-api-v1"`) {
		t.Fatalf("V1 root route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "application/vnd.oai.openapi+json;version=3.1" || !strings.Contains(response.Body.String(), `"openapi"`) {
		t.Fatalf("V1 OpenAPI route: %d %s", response.Code, response.Body.String())
	}
}

type observationModeFacade struct{ compositionFacade }

func (observationModeFacade) V1Status() (V1Status, error) {
	return V1Status{Ownership: "unowned", Mode: "observe", ComputerID: "computer:local", AllowedActions: []string{"establish_entity"}}, nil
}

func TestV1HandlerRestrictsObservationMode(t *testing.T) {
	routes := NewV1Plugin().Routes(observationModeFacade{})

	request := httptest.NewRequest(http.MethodGet, "/v1/status", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"mode":"observe"`) {
		t.Fatalf("status route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/composition", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("safe observation route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/entity", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `"entity_not_established"`) {
		t.Fatalf("unowned Entity route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/pockets", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"ownership_required"`) {
		t.Fatalf("control route guard: %d %s", response.Code, response.Body.String())
	}
}

type entityFacade struct{ testFacade }

func (entityFacade) V1Entity() (V1ProfileSetup, error) {
	return V1ProfileSetup{Entity: V1Entity{ID: "entity:one", DisplayName: "Ada", Status: "active"}}, nil
}

func (entityFacade) V1EstablishEntity(_ context.Context, input V1ProfileSetupInput) (V1ProfileSetup, error) {
	return V1ProfileSetup{Profile: V1Profile{DisplayName: input.Profile.DisplayName}}, nil
}

func (entityFacade) V1RecoverEntity(_ context.Context, _ V1EntityRecoveryInput) (V1ProfileSetup, error) {
	return V1ProfileSetup{Entity: V1Entity{ID: "entity:recovered"}}, nil
}

func (entityFacade) V1EntitySecurity() (V1EntitySecurityView, error) {
	value := V1EntitySecurityView{Entity: V1EntitySecurity{SeedConfigured: true}}
	value.Identity.ID = "identity:one"
	return value, nil
}

func (entityFacade) V1EntitySecurityAction(input V1EntitySecurityActionInput) (V1EntityActionResult, error) {
	return V1EntityActionResult{Status: http.StatusOK, Value: map[string]string{"action": input.Action}}, nil
}

func (entityFacade) V1EntityAuthenticationAction(input V1EntitySecurityActionInput) (V1EntityActionResult, error) {
	return V1EntityActionResult{Status: http.StatusCreated, Value: map[string]string{"action": input.Action}}, nil
}

func TestV1HandlerOwnsEntityAndSecurityRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(entityFacade{})
	handler := routes[0].Handler

	request := httptest.NewRequest(http.MethodGet, "/v1/entity", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"entity:one"`) {
		t.Fatalf("entity read route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPut, "/v1/entity", strings.NewReader(`{"profile":{"displayName":"Ada"},"identity":{}}`))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"Ada"`) {
		t.Fatalf("entity establish route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/entity/recovery", strings.NewReader(`{"passphrase":"a long recovery passphrase"}`))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"entity:recovered"`) {
		t.Fatalf("entity recovery route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/entity/security", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"seedConfigured":true`) {
		t.Fatalf("entity security route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/entity/security/actions", strings.NewReader(`{"action":"export-recovery-kit"}`))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"export-recovery-kit"`) {
		t.Fatalf("entity security action route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/entity/security/authentication", strings.NewReader(`{"action":"finish"}`))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"finish"`) {
		t.Fatalf("entity authentication route: %d %s", response.Code, response.Body.String())
	}
}

type activityFacade struct{ testFacade }

func (activityFacade) V1Activity() ([]V1Activity, error) {
	return []V1Activity{{ID: "activity:one", Kind: "computer.updated", Title: "Computer checked"}}, nil
}

func TestV1HandlerOwnsActivityRoute(t *testing.T) {
	routes := NewV1Plugin().Routes(activityFacade{})
	request := httptest.NewRequest(http.MethodGet, "/v1/activity", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"activity:one"`) {
		t.Fatalf("activity route: %d %s", response.Code, response.Body.String())
	}
}

type capabilityFacade struct{ testFacade }

func (capabilityFacade) V1Capabilities() ([]V1Capability, error) {
	return []V1Capability{{ID: "package:xallet.io/shell:computer", Kind: "package", Name: "Shell", Status: "ready"}}, nil
}

func (capabilityFacade) V1CapabilityExplanation(id string) (V1CapabilityExplanation, bool, error) {
	if id != "package:xallet.io/shell:computer" {
		return V1CapabilityExplanation{}, false, nil
	}
	return V1CapabilityExplanation{Capability: V1Capability{ID: id}, Resolution: V1CapabilityResolution{Status: "selected"}}, true, nil
}

func TestV1HandlerOwnsCapabilityRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(capabilityFacade{})

	request := httptest.NewRequest(http.MethodGet, "/v1/capabilities", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"package:xallet.io/shell:computer"`) {
		t.Fatalf("capabilities route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/capabilities/explain?id=package:xallet.io%2Fshell%3Acomputer", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"selected"`) {
		t.Fatalf("capability explanation route: %d %s", response.Code, response.Body.String())
	}
}

type operationFacade struct{ testFacade }

func (operationFacade) V1Operation(id string) (V1Operation, bool, error) {
	if id != "operation:one" {
		return V1Operation{}, false, nil
	}
	return V1Operation{ID: id, Kind: "pocket.start", Status: "completed"}, true, nil
}

func TestV1HandlerOwnsOperationRoute(t *testing.T) {
	routes := NewV1Plugin().Routes(operationFacade{})
	request := httptest.NewRequest(http.MethodGet, "/v1/operations/operation:one", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"operation:one"`) {
		t.Fatalf("operation route: %d %s", response.Code, response.Body.String())
	}
}

type connectionFacade struct{ testFacade }

func (connectionFacade) V1Connections() ([]V1Connection, error) {
	return []V1Connection{{ID: "account:one", Kind: "account", Name: "Personal"}}, nil
}

func (connectionFacade) V1Connection(id string) (V1Connection, bool, error) {
	if id != "account:one" {
		return V1Connection{}, false, nil
	}
	return V1Connection{ID: id, Kind: "account", Name: "Personal"}, true, nil
}

func TestV1HandlerOwnsConnectionReadRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(connectionFacade{})

	request := httptest.NewRequest(http.MethodGet, "/v1/connections", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"account:one"`) {
		t.Fatalf("connections route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/connections/account:one", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"Personal"`) {
		t.Fatalf("connection route: %d %s", response.Code, response.Body.String())
	}
}

type connectionMutationFacade struct{ testFacade }

func (connectionMutationFacade) V1CreateConnection(input V1ConnectionInput) (V1Connection, error) {
	return V1Connection{ID: "account:created", Kind: input.Kind, Name: input.Name, Status: input.Status}, nil
}

func (connectionMutationFacade) V1UpdateConnection(id string, input V1ConnectionInput) (V1Connection, bool, error) {
	if id != "account:one" {
		return V1Connection{}, false, nil
	}
	return V1Connection{ID: id, Kind: "account", Name: input.Name}, true, nil
}

func TestV1HandlerOwnsConnectionMutationRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(connectionMutationFacade{})

	request := httptest.NewRequest(http.MethodPost, "/v1/connections", strings.NewReader(`{"kind":"account","name":"Personal"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"account:created"`) {
		t.Fatalf("create connection route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPatch, "/v1/connections/account:one", strings.NewReader(`{"name":"Private"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"Private"`) {
		t.Fatalf("update connection route: %d %s", response.Code, response.Body.String())
	}
}

type connectionActionFacade struct{ testFacade }

func (connectionActionFacade) V1ConnectionAction(input V1ActionInput) (V1PairingActionResult, error) {
	if input.Action != "start-pairing" {
		return V1PairingActionResult{}, fmt.Errorf("unsupported connection action")
	}
	return V1PairingActionResult{Operation: V1Operation{ID: "operation:pairing", Status: "accepted"}, Pairing: &V1PairingToken{Token: "pairing-token", EntityID: "entity:one"}}, nil
}

func TestV1HandlerOwnsConnectionActionRoute(t *testing.T) {
	routes := NewV1Plugin().Routes(connectionActionFacade{})
	request := httptest.NewRequest(http.MethodPost, "/v1/connections/actions", strings.NewReader(`{"action":"start-pairing"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"pairing-token"`) {
		t.Fatalf("connection action route: %d %s", response.Code, response.Body.String())
	}
}

type workloadFacade struct{ testFacade }

func (workloadFacade) V1Pockets(string) ([]V1Pocket, error) {
	return []V1Pocket{{PocketID: "pocket:one", Name: "Development", Items: []json.RawMessage{}, Loads: []V1Load{}}}, nil
}

func (workloadFacade) V1Pocket(id string) (V1Pocket, bool, error) {
	if id != "pocket:one" {
		return V1Pocket{}, false, nil
	}
	return V1Pocket{PocketID: id, Name: "Development", Items: []json.RawMessage{}, Loads: []V1Load{}}, true, nil
}

func (workloadFacade) V1CreatePocket(input V1PocketInput) (V1Pocket, error) {
	return V1Pocket{PocketID: "pocket:created", Name: input.Name, Items: []json.RawMessage{}, Loads: []V1Load{}}, nil
}

func (workloadFacade) V1UpdatePocket(id string, input V1PocketInput) (V1Pocket, bool, error) {
	return V1Pocket{PocketID: id, Name: input.Name, Items: []json.RawMessage{}, Loads: []V1Load{}}, true, nil
}

func (workloadFacade) V1PocketAction(id string, input V1ActionInput) (V1Operation, error) {
	return V1Operation{ID: "operation:pocket:" + id, Kind: "pocket." + input.Action, Status: "accepted"}, nil
}

func (workloadFacade) V1Loads() ([]V1Load, error) {
	return []V1Load{{LoadID: "load:one", PocketID: "pocket:one", ItemID: "worker:one", Kind: "worker", Status: "running"}}, nil
}

func (workloadFacade) V1Load(id string) (V1Load, bool, error) {
	if id != "load:one" {
		return V1Load{}, false, nil
	}
	return V1Load{LoadID: id, PocketID: "pocket:one", ItemID: "worker:one", Kind: "worker", Status: "running"}, true, nil
}

func (workloadFacade) V1LoadAction(id string, input V1ActionInput) (V1Operation, error) {
	return V1Operation{ID: "operation:load:" + id, Kind: "load." + input.Action, Status: "accepted"}, nil
}

func TestV1HandlerOwnsPocketAndLoadRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(workloadFacade{})
	serve := func(method, path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		routes[0].Handler.ServeHTTP(response, request)
		return response
	}
	if response := serve(http.MethodGet, "/v1/pockets", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"pocket:one"`) {
		t.Fatalf("list pockets: %d %s", response.Code, response.Body.String())
	}
	if response := serve(http.MethodPost, "/v1/pockets", `{"name":"Development","items":[]}`); response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"pocket:created"`) {
		t.Fatalf("create pocket: %d %s", response.Code, response.Body.String())
	}
	if response := serve(http.MethodPost, "/v1/pockets/pocket:one/actions", `{"action":"start"}`); response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"pocket.start"`) {
		t.Fatalf("pocket action: %d %s", response.Code, response.Body.String())
	}
	if response := serve(http.MethodGet, "/v1/loads/load:one", ""); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"running"`) {
		t.Fatalf("load: %d %s", response.Code, response.Body.String())
	}
	if response := serve(http.MethodPost, "/v1/loads/load:one/actions", `{"action":"restart"}`); response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"load.restart"`) {
		t.Fatalf("load action: %d %s", response.Code, response.Body.String())
	}
}

type workerHandoffFacade struct{ testFacade }

func (workerHandoffFacade) V1WorkerHandoffs() ([]V1WorkerHandoff, error) {
	return []V1WorkerHandoff{{ID: "handoff:one", Protocol: "xallet.worker.handoff.v1", Stage: "requested", Mode: "restart"}}, nil
}

func (workerHandoffFacade) V1WorkerHandoff(id string) (V1WorkerHandoff, bool, error) {
	if id != "handoff:one" {
		return V1WorkerHandoff{}, false, nil
	}
	return V1WorkerHandoff{ID: id, Protocol: "xallet.worker.handoff.v1", Stage: "requested", Mode: "restart"}, true, nil
}

func (workerHandoffFacade) V1WorkerHandoffAction(_ context.Context, id string, input V1ActionInput) (V1WorkerHandoff, error) {
	return V1WorkerHandoff{ID: id, Protocol: "xallet.worker.handoff.v1", Stage: input.Action, Mode: "restart"}, nil
}

func TestV1HandlerOwnsWorkerHandoffRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(workerHandoffFacade{})
	request := httptest.NewRequest(http.MethodGet, "/v1/worker-handoffs", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"handoff:one"`) {
		t.Fatalf("worker handoff list: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/v1/worker-handoffs/handoff:one/actions", strings.NewReader(`{"action":"cancel"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"stage":"cancel"`) {
		t.Fatalf("worker handoff action: %d %s", response.Code, response.Body.String())
	}
}

type computerFacade struct{ testFacade }

func (computerFacade) V1Computers() ([]V1ComputerMonitorEntry, error) {
	return []V1ComputerMonitorEntry{{NodeID: "computer:one", Platform: "desktop", TrustLevel: "trusted"}}, nil
}

func (computerFacade) V1Computer(id string) (V1ComputerDetail, bool, error) {
	if id != "computer:one" {
		return V1ComputerDetail{}, false, nil
	}
	return V1ComputerDetail{
		V1ComputerMonitorEntry: V1ComputerMonitorEntry{NodeID: id, Platform: "desktop"},
		Packages: []V1ComputerPackage{{
			V1SoftwarePackage: V1SoftwarePackage{ID: "xallet.io/manager", Name: "Manager", Roles: []string{"manager", "worker"}},
			Installations:     []V1Installation{},
		}},
		Packs: []V1SoftwarePack{
			{ID: "pack:one", Kind: "worker", PackageID: "xallet.io/manager", ParentPackID: "container:one"},
			{ID: "container:one", Kind: "container", ManagerPackageID: "xallet.io/manager"},
		},
		Packets: V1ComputerPackets{
			Volumes:     V1PacketCollection{Status: "not_observed", Items: []V1Packet{}},
			Networks:    V1PacketCollection{Status: "complete", Items: []V1Packet{{ID: "packet:network:computer", Kind: "network", Name: "Computer network", Status: "available"}}},
			Peripherals: V1PacketCollection{Status: "unsupported", Items: []V1Packet{}},
		},
		Relations: []V1SoftwareRelation{
			{From: "container:one", To: "pack:one", Kind: "contains"},
			{From: "container:one", To: "packet:network:computer", Kind: "uses"},
			{From: "pack:one", To: "packet:network:computer", Kind: "uses"},
			{From: "xallet.io/manager", To: "packet:network:computer", Kind: "uses"},
		},
	}, true, nil
}

func (computerFacade) V1ComputerAction(id string, input V1ActionInput) (V1Operation, error) {
	return V1Operation{ID: "operation:" + id, Kind: "computer." + input.Action, Status: "accepted"}, nil
}

type observationComputerFacade struct{ computerFacade }

func (observationComputerFacade) V1Status() (V1Status, error) {
	return V1Status{Ownership: "unowned", Mode: "observe", ComputerID: "computer:one"}, nil
}

func TestV1HandlerOwnsComputerRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(computerFacade{})
	request := httptest.NewRequest(http.MethodGet, "/v1/computers", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"computer:one"`) {
		t.Fatalf("computer list: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/computers/computer:one", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"packages"`) || !strings.Contains(response.Body.String(), `"packets"`) || strings.Contains(response.Body.String(), `"software"`) {
		t.Fatalf("Computer hierarchy: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/computers/computer:one/packs", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"pack:one"`) || !strings.Contains(response.Body.String(), `"kind":"container"`) || strings.Contains(response.Body.String(), `"containers"`) {
		t.Fatalf("Computer Packs: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/computers/computer:one/packs/pack:one/packets", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"packet:network:computer"`) {
		t.Fatalf("Worker Pack Packet use: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/computers/computer:one/packs/container:one/packets", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"packet:network:computer"`) {
		t.Fatalf("Container Pack Packet use: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/computers/computer:one/packages/xallet.io%2Fmanager/packets", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"packet:network:computer"`) {
		t.Fatalf("Package Packet use: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/computers/computer:one/packets/networks/packet:network:computer", nil)
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"kind":"network"`) {
		t.Fatalf("nested Network Packet: %d %s", response.Code, response.Body.String())
	}
	request = httptest.NewRequest(http.MethodPost, "/v1/computers/computer:one/actions", strings.NewReader(`{"action":"refresh"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"computer.refresh"`) {
		t.Fatalf("computer action: %d %s", response.Code, response.Body.String())
	}

	routes = NewV1Plugin().Routes(observationComputerFacade{})
	request = httptest.NewRequest(http.MethodPost, "/v1/computers/computer:one/actions", strings.NewReader(`{"action":"refresh"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"computer.refresh"`) {
		t.Fatalf("observation-mode Computer refresh: %d %s", response.Code, response.Body.String())
	}
}

type permissionFacade struct{ testFacade }

func (permissionFacade) V1Permissions() ([]V1Permission, error) {
	return []V1Permission{{ID: "grant:one", Kind: "policy", Name: "Read messages", Status: "active"}}, nil
}

func (permissionFacade) V1Permission(id string) (V1Permission, bool, error) {
	if id != "grant:one" {
		return V1Permission{}, false, nil
	}
	return V1Permission{ID: id, Kind: "policy", Name: "Read messages"}, true, nil
}

func (permissionFacade) V1CreatePermission(input V1PermissionInput) (V1Permission, error) {
	return V1Permission{ID: "grant:created", Kind: "policy", Name: input.Name}, nil
}

func (permissionFacade) V1UpdatePermission(id string, input V1PermissionInput) (V1Permission, bool, error) {
	if id != "grant:one" {
		return V1Permission{}, false, nil
	}
	return V1Permission{ID: id, Kind: "policy", Name: input.Name}, true, nil
}

func TestV1HandlerOwnsPermissionCRUDRoutes(t *testing.T) {
	routes := NewV1Plugin().Routes(permissionFacade{})

	request := httptest.NewRequest(http.MethodGet, "/v1/permissions", nil)
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"grant:one"`) {
		t.Fatalf("permissions route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPost, "/v1/permissions", strings.NewReader(`{"kind":"account","name":"Read messages"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"grant:created"`) {
		t.Fatalf("create permission route: %d %s", response.Code, response.Body.String())
	}

	request = httptest.NewRequest(http.MethodPatch, "/v1/permissions/grant:one", strings.NewReader(`{"name":"Write messages"}`))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"Write messages"`) {
		t.Fatalf("update permission route: %d %s", response.Code, response.Body.String())
	}
}

type permissionActionFacade struct{ testFacade }

func (permissionActionFacade) V1PermissionAction(id string, input V1ActionInput) (V1Operation, error) {
	if id != "approval:one" || input.Action != "approve" {
		return V1Operation{}, fmt.Errorf("unsupported permission action")
	}
	return V1Operation{ID: "operation:approval", Kind: "permission.approve", Status: "accepted"}, nil
}

func TestV1HandlerOwnsPermissionActionRoute(t *testing.T) {
	routes := NewV1Plugin().Routes(permissionActionFacade{})
	request := httptest.NewRequest(http.MethodPost, "/v1/permissions/approval:one/actions", strings.NewReader(`{"action":"approve"}`))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	routes[0].Handler.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"operation:approval"`) {
		t.Fatalf("permission action route: %d %s", response.Code, response.Body.String())
	}
}
