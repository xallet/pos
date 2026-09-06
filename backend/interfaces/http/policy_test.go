package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type policySourceStub struct{}

func (policySourceStub) ListGrants(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"grants":[]}`)}, nil
}
func (policySourceStub) CreateGrant(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"grant:one"}`), Status: http.StatusCreated}, nil
}
func (policySourceStub) PatchGrant(context.Context, string, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"grant:one"}`)}, nil
}
func (policySourceStub) ListRoutes(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"routes":[]}`)}, nil
}
func (policySourceStub) CreateRoute(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"route:one"}`), Status: http.StatusCreated}, nil
}
func (policySourceStub) PatchRoute(context.Context, string, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"route:one"}`)}, nil
}

func TestPolicyHandlersOwnGrantAndRouteCollections(t *testing.T) {
	grantHandler := NewGrantsHandler(policySourceStub{})
	routeHandler := NewRoutesHandler(policySourceStub{})
	for _, test := range []struct {
		handler http.Handler
		method  string
		path    string
		body    string
		want    string
	}{
		{grantHandler, http.MethodGet, "/api/grants", "", `"grants"`},
		{grantHandler, http.MethodPost, "/api/grants", `{}`, `"grant:one"`},
		{grantHandler, http.MethodPatch, "/api/grants/grant:one", `{}`, `"grant:one"`},
		{routeHandler, http.MethodGet, "/api/routes", "", `"routes"`},
		{routeHandler, http.MethodPost, "/api/routes", `{}`, `"route:one"`},
		{routeHandler, http.MethodPatch, "/api/routes/route:one", `{}`, `"route:one"`},
	} {
		response := httptest.NewRecorder()
		test.handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code >= 400 || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}
