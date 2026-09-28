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

type runtimeInventorySourceStub struct {
	inventories []json.RawMessage
	refreshed   json.RawMessage
	err         error
}

func (stub runtimeInventorySourceStub) RuntimeInventories() ([]json.RawMessage, error) {
	return stub.inventories, stub.err
}

func (stub runtimeInventorySourceStub) RefreshLocalRuntimeInventory(context.Context) (json.RawMessage, error) {
	return stub.refreshed, stub.err
}

func TestRuntimeInventoriesHandlerOwnsCollectionEnvelope(t *testing.T) {
	handler := NewRuntimeInventoriesHandler(runtimeInventorySourceStub{inventories: []json.RawMessage{
		json.RawMessage(`{"schema":"xallet.runtime.inventory.v1","nodeId":"computer:one"}`),
	}})

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/inventories", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status: %d %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if !strings.Contains(body, `"inventories":[{"schema":"xallet.runtime.inventory.v1","nodeId":"computer:one"}]`) {
		t.Fatalf("unexpected inventory response: %s", body)
	}
}

func TestLocalRuntimeInventoryHandlerGuardsMethodAndSourceFailures(t *testing.T) {
	handler := NewLocalRuntimeInventoryHandler(runtimeInventorySourceStub{err: errors.New("probe unavailable")})

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/inventories/local", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method guard: %d", response.Code)
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/api/inventories/local", nil))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "probe unavailable") {
		t.Fatalf("source failure: %d %s", response.Code, response.Body.String())
	}
}

func TestLocalRuntimeInventoryHandlerWritesNormalizedInventory(t *testing.T) {
	handler := NewLocalRuntimeInventoryHandler(runtimeInventorySourceStub{
		refreshed: json.RawMessage(`{"schema":"xallet.runtime.inventory.v1","nodeId":"computer:local"}`),
	})

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/api/inventories/local", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"nodeId":"computer:local"`) {
		t.Fatalf("unexpected refresh response: %d %s", response.Code, response.Body.String())
	}
}
