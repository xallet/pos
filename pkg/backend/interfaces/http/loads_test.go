package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

type loadSourceStub struct{}

func (loadSourceStub) ListLoads(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`[]`)}, nil
}
func (loadSourceStub) AcceptLoadCommand(_ context.Context, request LoadCollectionRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"accepted":true,"bytes":` + strconv.Itoa(len(request.Body)) + `}`), Status: http.StatusAccepted}, nil
}

func TestLoadCollectionHandlerOwnsCollectionAndCommandRoutes(t *testing.T) {
	handler := NewLoadCollectionHandler(loadSourceStub{})
	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/loads", nil))
	if get.Code != http.StatusOK {
		t.Fatalf("GET /api/loads: %d %s", get.Code, get.Body.String())
	}
	post := httptest.NewRecorder()
	handler.ServeHTTP(post, httptest.NewRequest(http.MethodPost, "/api/loads", strings.NewReader(`{}`)))
	if post.Code != http.StatusAccepted || !strings.Contains(post.Body.String(), `"accepted":true`) {
		t.Fatalf("POST /api/loads: %d %s", post.Code, post.Body.String())
	}
}
