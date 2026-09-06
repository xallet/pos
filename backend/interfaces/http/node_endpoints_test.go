package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type nodeEndpointSourceStub struct{}

func (nodeEndpointSourceStub) ListNodeEndpoints(context.Context, string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"endpoints":[]}`)}, nil
}
func (nodeEndpointSourceStub) CreateNodeEndpoint(context.Context, string, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"endpoint:one"}`), Status: http.StatusCreated}, nil
}
func (nodeEndpointSourceStub) PatchNodeEndpoint(context.Context, string, string, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"endpoint:one"}`)}, nil
}

func TestNodeEndpointsHandlerOwnsListCreateAndPatch(t *testing.T) {
	handler := NewNodeEndpointsHandler(nodeEndpointSourceStub{})
	for _, test := range []struct {
		method string
		path   string
		body   string
		want   string
	}{
		{http.MethodGet, "/api/nodes/node:one/endpoints", "", `"endpoints"`},
		{http.MethodPost, "/api/nodes/node:one/endpoints", `{}`, `"endpoint:one"`},
		{http.MethodPatch, "/api/nodes/node:one/endpoints/endpoint:one", `{}`, `"endpoint:one"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code >= 400 || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
