package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type ingressSourceStub struct{}

func (ingressSourceStub) ListIngresses(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"ingresses":[]}`)}, nil
}
func (ingressSourceStub) CreateIngress(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"ingress:one"}`), Status: http.StatusCreated}, nil
}

func TestIngressHandlerOwnsConfigurationRoutes(t *testing.T) {
	handler := NewIngressHandler(ingressSourceStub{})
	for _, test := range []struct {
		method string
		body   string
		status int
		want   string
	}{
		{http.MethodGet, "", http.StatusOK, `"ingresses"`},
		{http.MethodPost, `{}`, http.StatusCreated, `"ingress:one"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, "/api/ingress", strings.NewReader(test.body)))
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s: %d %s", test.method, response.Code, response.Body.String())
		}
	}
}
