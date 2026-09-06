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
	handler := NewLoadPlacementHandler(loadPlacementReadSourceStub{}, "placement", fallback)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/api/loads/load-one/placement", strings.NewReader(`{}`)))
	if response.Code != http.StatusAccepted {
		t.Fatalf("expected fallback status, got %d", response.Code)
	}
}
