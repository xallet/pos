package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoadSubtreeHandlerDispatchesStableAndLegacyPaths(t *testing.T) {
	var calls []string
	source := loadSubtreeSourceStub{
		get:       func(id string) InterfaceResponse { calls = append(calls, "get:"+id); return InterfaceResponse{} },
		byService: func(id string) InterfaceResponse { calls = append(calls, "service:"+id); return InterfaceResponse{} },
		action: func(action, id string) InterfaceResponse {
			calls = append(calls, action+":"+id)
			return InterfaceResponse{}
		},
	}
	legacy := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls = append(calls, "legacy")
		w.WriteHeader(http.StatusAccepted)
	})
	handler := NewLoadSubtreeHandler(source, legacy)
	for _, test := range []struct {
		method string
		path   string
		want   string
	}{
		{http.MethodGet, "/api/loads/load-one", "get:load-one"},
		{http.MethodGet, "/api/loads/by-service-id/telegram-headless", "service:telegram-headless"},
		{http.MethodGet, "/api/loads/load-one/status", "status:load-one"},
		{http.MethodPost, "/api/loads/load-one/start", "start:load-one"},
		{http.MethodPost, "/api/loads/load-one/placement/move", "legacy"},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(`{}`)))
		if response.Code != http.StatusOK && response.Code != http.StatusAccepted {
			t.Fatalf("%s %s: status %d", test.method, test.path, response.Code)
		}
	}
	want := []string{"get:load-one", "service:telegram-headless", "status:load-one", "start:load-one", "legacy"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %#v, want %#v", calls, want)
	}
}

type loadSubtreeSourceStub struct {
	get       func(string) InterfaceResponse
	byService func(string) InterfaceResponse
	action    func(string, string) InterfaceResponse
}

func (stub loadSubtreeSourceStub) GetLoad(_ context.Context, request LoadDetailRequest) (InterfaceResponse, error) {
	return stub.get(request.ID), nil
}

func (stub loadSubtreeSourceStub) GetLoadByServiceID(_ context.Context, request LoadDetailRequest) (InterfaceResponse, error) {
	return stub.byService(request.ID), nil
}

func (stub loadSubtreeSourceStub) ExecuteLoadDetail(_ context.Context, request LoadDetailRequest) (InterfaceResponse, error) {
	return stub.action(request.Action, request.ID), nil
}
