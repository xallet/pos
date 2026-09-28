package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type nodeCollectionSourceStub struct{}

func (nodeCollectionSourceStub) ListNodes(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"nodes":[]}`)}, nil
}
func (nodeCollectionSourceStub) UpsertNode(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"nodeId":"node:one"}`), Status: http.StatusCreated}, nil
}

func TestNodeCollectionHandlerOwnsListAndCreate(t *testing.T) {
	handler := NewNodeCollectionHandler(nodeCollectionSourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"nodes"`) {
		t.Fatalf("list response: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/nodes", strings.NewReader(`{"entityId":"entity:one","nodeId":"node:one"}`)))
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"node:one"`) {
		t.Fatalf("create response: %d %s", response.Code, response.Body.String())
	}
}
