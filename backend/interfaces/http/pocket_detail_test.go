package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pocketDetailSourceStub struct{}

func (pocketDetailSourceStub) GetPocket(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"` + id + `"}`)}, nil
}
func (pocketDetailSourceStub) UpdatePocket(_ context.Context, request PocketDetailRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"` + request.ID + `"}`)}, nil
}

func TestPocketDetailHandlerOwnsSinglePocketRoute(t *testing.T) {
	handler := NewPocketDetailHandler(pocketDetailSourceStub{})
	for _, test := range []struct {
		method string
		body   string
	}{
		{http.MethodGet, ""},
		{http.MethodPut, `{}`},
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(test.method, "/api/pockets/pocket-one", strings.NewReader(test.body))
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"pocket-one"`) {
			t.Errorf("%s: %d %s", test.method, response.Code, response.Body.String())
		}
	}
}
