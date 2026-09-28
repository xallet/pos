package httpinterface

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type computerMonitorSourceStub struct {
	identity  json.RawMessage
	computers json.RawMessage
}

func (stub computerMonitorSourceStub) LocalPeerIdentity() (json.RawMessage, error) {
	return stub.identity, nil
}
func (stub computerMonitorSourceStub) ComputerMonitor() (json.RawMessage, error) {
	return stub.computers, nil
}

func TestComputerMonitorHandlersOwnReadOnlyResponses(t *testing.T) {
	handler := NewLocalPeerIdentityHandler(computerMonitorSourceStub{identity: json.RawMessage(`{"nodeId":"computer:local"}`)})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/identity", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"computer:local"`) {
		t.Fatalf("identity: %d %s", response.Code, response.Body.String())
	}

	handler = NewComputerMonitorHandler(computerMonitorSourceStub{computers: json.RawMessage(`{"computers":[{"nodeId":"computer:local"}]}`)})
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/computers", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"computers"`) {
		t.Fatalf("computers: %d %s", response.Code, response.Body.String())
	}
}
