package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type loadRuntimeSourceStub struct{}

func (loadRuntimeSourceStub) GetLoadLogs(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"loadId":"` + id + `"}`)}, nil
}

func (loadRuntimeSourceStub) SetLoadDesired(_ context.Context, request LoadDesiredRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"loadId":"` + request.ID + `"}`), Status: http.StatusAccepted}, nil
}

func TestLoadRuntimeHandlerDispatchesLogsAndDesired(t *testing.T) {
	fallback := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	handler := NewLoadRuntimeHandler(loadRuntimeSourceStub{}, fallback)
	logs := httptest.NewRecorder()
	handler.ServeHTTP(logs, httptest.NewRequest(http.MethodGet, "/api/loads/load-one/logs", nil))
	if logs.Code != http.StatusOK || !strings.Contains(logs.Body.String(), `"loadId":"load-one"`) {
		t.Fatalf("logs: %d %s", logs.Code, logs.Body.String())
	}
	desired := httptest.NewRecorder()
	handler.ServeHTTP(desired, httptest.NewRequest(http.MethodPut, "/api/loads/load-one/desired", strings.NewReader(`{"status":"running"}`)))
	if desired.Code != http.StatusAccepted || !strings.Contains(desired.Body.String(), `"loadId":"load-one"`) {
		t.Fatalf("desired: %d %s", desired.Code, desired.Body.String())
	}
	legacy := httptest.NewRecorder()
	handler.ServeHTTP(legacy, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/logs?source=remote", strings.NewReader(`{}`)))
	if legacy.Code != http.StatusTeapot {
		t.Fatalf("legacy fallback: %d", legacy.Code)
	}
}
