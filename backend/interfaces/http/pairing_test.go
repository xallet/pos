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

func TestPairingClaimTransportCannotCreateTokens(t *testing.T) {
	const path = "/rpc/xallet.peer.v1/pairing/claim"
	handler := NewPairingClaimTransportHandler(path, pairingSourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`)))
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"node:one"`) {
		t.Fatalf("claim: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/rpc/xallet.peer.v1/pairing/tokens", strings.NewReader(`{}`)))
	if response.Code != http.StatusNotFound {
		t.Fatalf("token creation leaked into claim transport: %d", response.Code)
	}
}
