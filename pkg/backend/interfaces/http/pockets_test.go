package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pocketSourceStub struct{}

func (pocketSourceStub) ListPockets(_ context.Context, serviceID string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"serviceId":"` + serviceID + `"}`)}, nil
}
func (pocketSourceStub) CreatePocket(_ context.Context, request PocketCollectionRequest) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"contentType":"` + request.ContentType + `"}`), Status: http.StatusCreated}, nil
}

func TestPocketCollectionHandlerOwnsCollectionRoute(t *testing.T) {
	handler := NewPocketCollectionHandler(pocketSourceStub{})
	get := httptest.NewRecorder()
	handler.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/pockets?serviceId=browser", nil))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"serviceId":"browser"`) {
		t.Fatalf("GET /api/pockets: %d %s", get.Code, get.Body.String())
	}
	post := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/pockets", strings.NewReader(`{}`))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(post, request)
	if post.Code != http.StatusCreated || !strings.Contains(post.Body.String(), `"contentType":"application/json"`) {
		t.Fatalf("POST /api/pockets: %d %s", post.Code, post.Body.String())
	}
}
