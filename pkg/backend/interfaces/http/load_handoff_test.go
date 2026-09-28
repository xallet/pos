package httpinterface

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type loadHandoffSourceStub struct{}

func (loadHandoffSourceStub) HandoffLoad(_ context.Context, request LoadHandoffRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: []byte(`{"loadId":"` + request.ID + `"}`), Status: http.StatusAccepted}, nil
}

func TestLoadHandoffHandlerDispatchesPlacedLoad(t *testing.T) {
	response := httptest.NewRecorder()
	NewLoadHandoffHandler(loadHandoffSourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/loads/load-one/handoff", strings.NewReader(`{"targetNodeId":"node-two"}`)))
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), `"loadId":"load-one"`) {
		t.Fatalf("unexpected response: %d %s", response.Code, response.Body.String())
	}
}
