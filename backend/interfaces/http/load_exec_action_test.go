package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type loadExecActionSourceStub struct{}

func (loadExecActionSourceStub) ExecuteLoadAction(_ context.Context, request LoadExecActionRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"loadId":"` + request.ID + `"}`)}, nil
}

func TestLoadExecActionHandlerDispatchesPlacedLoad(t *testing.T) {
	response := httptest.NewRecorder()
	NewLoadExecActionHandler(loadExecActionSourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/exec", strings.NewReader(`{"command":["echo"]}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"loadId":"load-one"`) {
		t.Fatalf("unexpected response: %d %s", response.Code, response.Body.String())
	}
}
