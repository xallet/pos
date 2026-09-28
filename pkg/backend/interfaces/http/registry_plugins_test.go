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

type registryPluginSourceStub struct {
	collection json.RawMessage
	status     json.RawMessage
	found      bool
	action     json.RawMessage
	actionCode int
	err        error
}

func (stub registryPluginSourceStub) RegistryPlugins(context.Context) (json.RawMessage, error) {
	return stub.collection, stub.err
}

func (stub registryPluginSourceStub) RegistryPluginStatus(context.Context, string) (json.RawMessage, bool, error) {
	return stub.status, stub.found, stub.err
}

func (stub registryPluginSourceStub) RegistryPluginAction(context.Context, string, string) (json.RawMessage, int, error) {
	return stub.action, stub.actionCode, stub.err
}

func TestRegistryPluginHandlerOwnsCollectionAndActions(t *testing.T) {
	handler := NewRegistryPluginHandler(registryPluginSourceStub{
		collection: json.RawMessage(`{"plugins":[{"id":"xallet.io/example"}]}`),
		status:     json.RawMessage(`{"pluginId":"xallet.io/example","status":"ready"}`), found: true,
		action: json.RawMessage(`{"pluginId":"xallet.io/example","status":"starting"}`), actionCode: http.StatusOK,
	})

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/registry/plugins", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "xallet.io/example") {
		t.Fatalf("collection response: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/registry/plugins/xallet.io/example/status", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"ready"`) {
		t.Fatalf("status response: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/registry/plugins/xallet.io/example/restart", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"starting"`) {
		t.Fatalf("action response: %d %s", response.Code, response.Body.String())
	}
}

func TestRegistryPluginHandlerMapsFailures(t *testing.T) {
	handler := NewRegistryPluginHandler(registryPluginSourceStub{err: errors.New("registry unavailable")})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/registry/plugins", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("source failure status: %d", response.Code)
	}

	handler = NewRegistryPluginHandler(registryPluginSourceStub{})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/registry/plugins/missing/status", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("missing plugin status: %d", response.Code)
	}
}
