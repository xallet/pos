package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type engineOperationSourceStub struct{}

func (engineOperationSourceStub) ExecuteEngineOperation(context.Context, EngineOperationRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"ok":true}`)}, nil
}

func TestEngineOperationHandlerOwnsOperationPath(t *testing.T) {
	handler := NewEngineOperationHandler(engineOperationSourceStub{})
	for _, test := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/engines/docker/events"},
		{http.MethodPost, "/api/engines/docker/login"},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(`{}`)))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"ok"`) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
