package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pocketActionSourceStub struct{}

func (pocketActionSourceStub) ExecutePocketAction(_ context.Context, request PocketActionRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"pocketId":"` + request.ID + `","action":"` + request.Action + `"}`)}, nil
}

func TestPocketActionHandlerDispatchesActions(t *testing.T) {
	handler := NewPocketActionHandler(pocketActionSourceStub{})
	for _, test := range []struct {
		method string
		path   string
		body   string
		want   string
	}{
		{http.MethodGet, "/api/pockets/pocket-one/status", "", `"action":"status"`},
		{http.MethodPut, "/api/pockets/pocket-one/desired", `{"status":"running"}`, `"action":"desired"`},
		{http.MethodPost, "/api/pockets/pocket-one/restart", "", `"action":"restart"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.want) {
			t.Fatalf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
