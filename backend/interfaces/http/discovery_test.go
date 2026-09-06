package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type discoverySourceStub struct{}

func (discoverySourceStub) Discovery(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"nodeId":"node-one"}`)}, nil
}

func TestDiscoveryHandlerOwnsAPIProjection(t *testing.T) {
	response := httptest.NewRecorder()
	NewDiscoveryHandler(discoverySourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/discovery", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"nodeId":"node-one"`) {
		t.Fatalf("unexpected discovery response: %d %s", response.Code, response.Body.String())
	}
}
