package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pairingSourceStub struct{}

func (pairingSourceStub) CreatePairingToken(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"token":"pair:one"}`), Status: http.StatusCreated}, nil
}
func (pairingSourceStub) ClaimPairing(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"nodeId":"node:one"}`), Status: http.StatusCreated}, nil
}

func TestPairingHandlerOwnsTokenAndClaimRoutes(t *testing.T) {
	handler := NewPairingHandler(pairingSourceStub{})
	for _, test := range []struct {
		path string
		want string
	}{
		{"/api/pairing/tokens", `"pair:one"`},
		{"/api/pairing/claim", `"node:one"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, test.path, strings.NewReader(`{}`)))
		if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s: %d %s", test.path, response.Code, response.Body.String())
		}
	}
}
