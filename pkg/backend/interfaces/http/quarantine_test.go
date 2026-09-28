package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type quarantineSourceStub struct{}

func (quarantineSourceStub) ListQuarantine(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"events":[]}`)}, nil
}
func (quarantineSourceStub) LinkQuarantined(context.Context, string, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"linked":true}`)}, nil
}

func TestQuarantineHandlerOwnsListAndLink(t *testing.T) {
	handler := NewQuarantineHandler(quarantineSourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/quarantine", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"events"`) {
		t.Fatalf("list response: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/quarantine/event:one/link", strings.NewReader(`{}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"linked":true`) {
		t.Fatalf("link response: %d %s", response.Code, response.Body.String())
	}
}
