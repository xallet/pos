package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type loadPlacementLogsSourceStub struct{}

func (loadPlacementLogsSourceStub) GetLoadPlacementLogs(_ context.Context, request LoadPlacementLogsRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"loadId":"` + request.ID + `"}`)}, nil
}

func TestLoadPlacementLogsHandlerDispatchesPlacedLoad(t *testing.T) {
	response := httptest.NewRecorder()
	NewLoadPlacementLogsHandler(loadPlacementLogsSourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/placement/logs", strings.NewReader(`{"tail":20}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"loadId":"load-one"`) {
		t.Fatalf("unexpected response: %d %s", response.Code, response.Body.String())
	}
}
