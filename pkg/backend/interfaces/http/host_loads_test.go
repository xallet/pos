package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type hostLoadSourceStub struct{}

func (hostLoadSourceStub) ListHostLoads(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"loads":[]`)}, nil
}
func (hostLoadSourceStub) GetHostLoad(_ context.Context, request HostLoadRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"` + request.ID + `"}`)}, nil
}

func TestHostLoadHandlerOwnsCollectionAndItemRoutes(t *testing.T) {
	handler := NewHostLoadHandler(hostLoadSourceStub{})
	for _, test := range []struct{ path, want string }{
		{"/api/host-loads", `"loads"`},
		{"/api/host-loads/python", `"id":"python"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, test.path, strings.NewReader("")))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s: %d %s", test.path, response.Code, response.Body.String())
		}
	}
}
