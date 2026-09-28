package httpinterface

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type registryServicesSourceStub struct{ value json.RawMessage }

func (stub registryServicesSourceStub) RegistryServices() (json.RawMessage, error) {
	return stub.value, nil
}

func TestRegistryServicesHandlerOwnsMethodAndResponse(t *testing.T) {
	handler := NewRegistryServicesHandler(registryServicesSourceStub{
		value: json.RawMessage(`{"schema":"xallet.registry.bundle.v1","services":[{"id":"xallet.test"}]}`),
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/registry/services", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"xallet.test"`) {
		t.Fatalf("response: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/registry/services", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method guard: %d", response.Code)
	}
}
