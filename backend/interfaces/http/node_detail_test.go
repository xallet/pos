package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type nodeDetailSourceStub struct{}

func (nodeDetailSourceStub) GetNode(_ context.Context, id string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"nodeId":"` + id + `"}`)}, nil
}
func (nodeDetailSourceStub) UpsertNode(_ context.Context, request NodeDetailRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"nodeId":"` + request.ID + `"}`), Status: http.StatusCreated}, nil
}

func TestNodeDetailHandlerOwnsSingleNodeRoute(t *testing.T) {
	get := httptest.NewRecorder()
	NewNodeDetailHandler(nodeDetailSourceStub{}).ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/nodes/node-one", nil))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"nodeId":"node-one"`) {
		t.Fatalf("get: %d %s", get.Code, get.Body.String())
	}
	post := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/node-one", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	NewNodeDetailHandler(nodeDetailSourceStub{}).ServeHTTP(post, req)
	if post.Code != http.StatusCreated || !strings.Contains(post.Body.String(), `"nodeId":"node-one"`) {
		t.Fatalf("post: %d %s", post.Code, post.Body.String())
	}
}
