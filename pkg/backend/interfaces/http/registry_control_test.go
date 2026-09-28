package httpinterface

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type registryControlSourceStub struct{ err error }

func (stub registryControlSourceStub) RegistryComposition(context.Context, string, json.RawMessage) (RegistryControlResponse, error) {
	if stub.err != nil {
		return RegistryControlResponse{}, stub.err
	}
	return RegistryControlResponse{Payload: json.RawMessage(`{"composition":{"id":"local"}}`), Status: http.StatusOK}, nil
}

func (stub registryControlSourceStub) RegistryObservationGrants(context.Context, string, json.RawMessage) (RegistryControlResponse, error) {
	return RegistryControlResponse{Payload: json.RawMessage(`{"grants":[]}`), Status: http.StatusOK}, nil
}

func TestRegistryControlHandlerOwnsCompositionAndGrantRoutes(t *testing.T) {
	handler := NewRegistryControlHandler(registryControlSourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/registry/composition", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"local"`) {
		t.Fatalf("composition response: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/api/registry/observation-grants", strings.NewReader(`{"packageId":"xallet.io/example"}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"grants":[]`) {
		t.Fatalf("grant response: %d %s", response.Code, response.Body.String())
	}
}

func TestRegistryControlHandlerMapsSourceFailure(t *testing.T) {
	handler := NewRegistryControlHandler(registryControlSourceStub{err: errors.New("registry unavailable")})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/registry/composition", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("source failure status: %d", response.Code)
	}
}
