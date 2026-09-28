package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type loadPlacementReadSourceStub struct{}

func (loadPlacementReadSourceStub) GetLoadPlacement(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"placement","id":"` + id + `"}`)}, nil
}
func (loadPlacementReadSourceStub) GetPlacementCandidates(_ context.Context, request LoadPlacementReadRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"candidates","id":"` + request.ID + `","preferred":"` + request.PreferredNodeID + `"}`)}, nil
}
func (loadPlacementReadSourceStub) GetLoadObservations(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"observations","id":"` + id + `"}`)}, nil
}
func (loadPlacementReadSourceStub) GetFailoverAssessment(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"failover","id":"` + id + `"}`)}, nil
}
func (loadPlacementReadSourceStub) GetLoadReplicaSet(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"replicas","id":"` + id + `"}`)}, nil
}
func (loadPlacementReadSourceStub) PlanLoadPlacement(_ context.Context, request LoadPlacementMutationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"plan","id":"` + request.ID + `"}`)}, nil
}
func (loadPlacementReadSourceStub) MoveLoadPlacement(_ context.Context, request LoadPlacementMutationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"move","id":"` + request.ID + `"}`)}, nil
}
func (loadPlacementReadSourceStub) DispatchLoad(_ context.Context, request LoadPlacementMutationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"dispatch","id":"` + request.ID + `"}`), Status: http.StatusAccepted}, nil
}
func (loadPlacementReadSourceStub) FailoverLoad(_ context.Context, request LoadPlacementMutationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"failover","id":"` + request.ID + `"}`), Status: http.StatusAccepted}, nil
}
func (loadPlacementReadSourceStub) ScaleLoad(_ context.Context, request LoadPlacementMutationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"action":"scale","id":"` + request.ID + `"}`)}, nil
}

func TestLoadPlacementHandlerDispatchesReadProjection(t *testing.T) {
	handler := NewLoadPlacementHandler(loadPlacementReadSourceStub{}, "candidates", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/loads/load-one/placement/candidates?preferredNodeId=node-a", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"preferred":"node-a"`) {
		t.Fatalf("unexpected response: %d %s", response.Code, response.Body.String())
	}
}

func TestLoadPlacementHandlerFallsBackForMutations(t *testing.T) {
	fallback := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	handler := NewLoadPlacementHandler(loadPlacementReadSourceStub{}, "candidates", fallback)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/placement/candidates", strings.NewReader(`{}`)))
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected fallback status, got %d", response.Code)
	}
}

func TestLoadPlacementHandlerDispatchesPlacementMutations(t *testing.T) {
	source := loadPlacementReadSourceStub{}
	plan := httptest.NewRecorder()
	NewLoadPlacementHandler(source, "placement", nil).ServeHTTP(plan, httptest.NewRequest(http.MethodPut, "/api/loads/load-one/placement", strings.NewReader(`{}`)))
	if plan.Code != http.StatusOK || !strings.Contains(plan.Body.String(), `"action":"plan"`) {
		t.Fatalf("plan: %d %s", plan.Code, plan.Body.String())
	}

	move := httptest.NewRecorder()
	NewLoadPlacementHandler(source, "move", nil).ServeHTTP(move, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/placement/move", strings.NewReader(`{}`)))
	if move.Code != http.StatusOK || !strings.Contains(move.Body.String(), `"action":"move"`) {
		t.Fatalf("move: %d %s", move.Code, move.Body.String())
	}
	dispatch := httptest.NewRecorder()
	NewLoadPlacementHandler(source, "dispatch", nil).ServeHTTP(dispatch, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/placement/dispatch", strings.NewReader(`{}`)))
	if dispatch.Code != http.StatusAccepted || !strings.Contains(dispatch.Body.String(), `"action":"dispatch"`) {
		t.Fatalf("dispatch: %d %s", dispatch.Code, dispatch.Body.String())
	}
	failover := httptest.NewRecorder()
	NewLoadPlacementHandler(source, "failover", nil).ServeHTTP(failover, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/placement/failover", nil))
	if failover.Code != http.StatusAccepted || !strings.Contains(failover.Body.String(), `"action":"failover"`) {
		t.Fatalf("failover: %d %s", failover.Code, failover.Body.String())
	}
	scale := httptest.NewRecorder()
	NewLoadPlacementHandler(source, "replicas", nil).ServeHTTP(scale, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/replicas", strings.NewReader(`{}`)))
	if scale.Code != http.StatusOK || !strings.Contains(scale.Body.String(), `"action":"scale"`) {
		t.Fatalf("scale: %d %s", scale.Code, scale.Body.String())
	}
}
