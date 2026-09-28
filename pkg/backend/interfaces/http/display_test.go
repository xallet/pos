package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type displaySourceStub struct{}

func (displaySourceStub) ExecuteDisplay(_ context.Context, request DisplayOperationRequest) (InterfaceResponse, error) {
	payload, _ := json.Marshal(map[string]any{"resource": request.Resource, "action": request.Action, "id": request.ID, "artifact": request.Artifact})
	return InterfaceResponse{Payload: payload}, nil
}

func TestDisplayHandlerOwnsRoutes(t *testing.T) {
	handler := NewDisplayHandler(displaySourceStub{})
	for _, test := range []struct {
		method string
		path   string
		body   string
		want   string
	}{
		{http.MethodGet, "/api/display/capabilities", "", `"action":"get"`},
		{http.MethodPost, "/api/display/surfaces", `{}`, `"action":"create"`},
		{http.MethodGet, "/api/display/surfaces/surface-one/capture", "", `"action":"capture"`},
		{http.MethodPost, "/api/display/surfaces/surface-one/input", `{}`, `"action":"input"`},
		{http.MethodPost, "/api/display/viewers", `{}`, `"action":"create"`},
		{http.MethodGet, "/api/display/viewers/viewer-one/signaling", "", `"action":"get-signaling"`},
		{http.MethodDelete, "/api/display/sessions/session-one", "", `"action":"delete"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
