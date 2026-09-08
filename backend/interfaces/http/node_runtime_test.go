package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type nodeRuntimeSourceStub struct{}

func (nodeRuntimeSourceStub) ListNodeLoads(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"nodeId":"` + id + `","loads":[]}`)}, nil
}
func (nodeRuntimeSourceStub) ListNodeRouteLeases(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"nodeId":"` + id + `","routeLeases":[]}`)}, nil
}

func TestNodeRuntimeHandlerDispatchesSubresources(t *testing.T) {
	handler := NewNodeRuntimeHandler(nodeRuntimeSourceStub{})
	for _, test := range []struct {
		path string
		want string
	}{
		{"/api/nodes/node-one/loads", `"loads":[]`},
		{"/api/nodes/node-one/route-leases", `"routeLeases":[]`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, test.path, nil))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), test.want) {
			t.Fatalf("%s: %d %s", test.path, response.Code, response.Body.String())
		}
	}
}
