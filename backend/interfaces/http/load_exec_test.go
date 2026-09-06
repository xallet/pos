package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type loadExecSourceStub struct{}

func (loadExecSourceStub) ExecuteLoad(_ context.Context, request LoadExecRequest) (InterfaceResponse, error) {
	payload, _ := json.Marshal(map[string]any{"bytes": len(request.Body)})
	return InterfaceResponse{Payload: payload}, nil
}

func TestLoadExecHandlerOwnsRoute(t *testing.T) {
	response := httptest.NewRecorder()
	NewLoadExecHandler(loadExecSourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/loads/exec", strings.NewReader(`{}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"bytes":2`) {
		t.Fatalf("unexpected response: %d %s", response.Code, response.Body.String())
	}
}
