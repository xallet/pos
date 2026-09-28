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

type engineInventorySourceStub struct {
	engines []json.RawMessage
	err     error
	refresh bool
}

func (stub *engineInventorySourceStub) EngineInventories(_ context.Context, refresh bool) ([]json.RawMessage, error) {
	stub.refresh = refresh
	return stub.engines, stub.err
}

func TestEngineInventoryHandlersOwnMethodsAndEnvelope(t *testing.T) {
	source := &engineInventorySourceStub{engines: []json.RawMessage{
		json.RawMessage(`{"engineId":"docker","available":true}`),
	}}
	response := httptest.NewRecorder()
	NewEngineInventoriesHandler(source).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/engines", nil))
	if response.Code != http.StatusOK || source.refresh || !strings.Contains(response.Body.String(), `"engineId":"docker"`) {
		t.Fatalf("engine inventory: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	NewEngineProbeHandler(source).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/engines/probe", nil))
	if response.Code != http.StatusOK || !source.refresh {
		t.Fatalf("engine probe: %d refresh=%v", response.Code, source.refresh)
	}
}

func TestEngineInventoryHandlersGuardMethodAndSourceFailure(t *testing.T) {
	response := httptest.NewRecorder()
	NewEngineInventoriesHandler(&engineInventorySourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/engines", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method guard: %d", response.Code)
	}

	response = httptest.NewRecorder()
	NewEngineProbeHandler(&engineInventorySourceStub{err: errors.New("probe unavailable")}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/engines/probe", nil))
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "probe unavailable") {
		t.Fatalf("source failure: %d %s", response.Code, response.Body.String())
	}
}
