package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type loadDetailSourceStub struct{}

func (loadDetailSourceStub) GetLoad(_ context.Context, request LoadDetailRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"` + request.ID + `"}`)}, nil
}
func (loadDetailSourceStub) GetLoadByServiceID(_ context.Context, request LoadDetailRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"serviceId":"` + request.ID + `"}`)}, nil
}
func (loadDetailSourceStub) ExecuteLoadDetail(_ context.Context, request LoadDetailRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"action":"` + request.Action + `"}`)}, nil
}

func TestLoadDetailHandlerOwnsDetailAndActionRoutes(t *testing.T) {
	get := httptest.NewRecorder()
	NewLoadDetailHandler(loadDetailSourceStub{}, "get").ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/loads/load-one", nil))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"id":"load-one"`) {
		t.Fatalf("get: %d %s", get.Code, get.Body.String())
	}
	action := httptest.NewRecorder()
	NewLoadDetailHandler(loadDetailSourceStub{}, "restart").ServeHTTP(action, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/restart", nil))
	if action.Code != http.StatusOK || !strings.Contains(action.Body.String(), `"action":"restart"`) {
		t.Fatalf("action: %d %s", action.Code, action.Body.String())
	}
}
