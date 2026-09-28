package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type workerHandoffSourceStub struct{}

func (workerHandoffSourceStub) AcceptWorkerHandoff(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"stage":"prepared"}`), Status: http.StatusAccepted}, nil
}
func (workerHandoffSourceStub) ActivateWorkerHandoff(context.Context, string, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"stage":"committed"}`)}, nil
}
func (workerHandoffSourceStub) CancelWorkerHandoff(context.Context, string, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"stage":"cancelled"}`)}, nil
}

func TestWorkerHandoffHandlerOwnsRemoteStages(t *testing.T) {
	handler := NewWorkerHandoffHandler(workerHandoffSourceStub{})
	for _, test := range []struct {
		path   string
		status int
		want   string
	}{
		{"/api/worker-handoffs", http.StatusAccepted, "prepared"},
		{"/api/worker-handoffs/handoff:one/activate", http.StatusOK, "committed"},
		{"/api/worker-handoffs/handoff:one/cancel", http.StatusOK, "cancelled"},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(`{}`)))
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s: %d %s", test.path, response.Code, response.Body.String())
		}
	}
}
