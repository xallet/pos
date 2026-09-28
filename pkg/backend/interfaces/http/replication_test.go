package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type replicationSourceStub struct{}

func (replicationSourceStub) PullReplication(context.Context, string, string, int, string) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"events":[]}`)}, nil
}
func (replicationSourceStub) PushReplication(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"applied":["event:one"]}`), Status: http.StatusCreated}, nil
}
func (replicationSourceStub) ListReplicationPeers(context.Context) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"peers":[]}`)}, nil
}
func (replicationSourceStub) ListSyncEvents(context.Context, string, int, int) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"events":[]}`)}, nil
}
func (replicationSourceStub) PushSyncEvents(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return InterfaceResponse{Payload: json.RawMessage(`{"ingested":[]}`), Status: http.StatusCreated}, nil
}

func TestReplicationHandlerOwnsReplicationAndSyncRoutes(t *testing.T) {
	handler := NewReplicationHandler(replicationSourceStub{})
	for _, test := range []struct {
		method string
		path   string
		body   string
		status int
		want   string
	}{
		{http.MethodGet, "/api/replication/events?limit=10", "", http.StatusOK, `"events"`},
		{http.MethodPost, "/api/replication/events", `{}`, http.StatusCreated, `"applied"`},
		{http.MethodGet, "/api/replication/peers", "", http.StatusOK, `"peers"`},
		{http.MethodGet, "/api/sync/events?waitMs=10", "", http.StatusOK, `"events"`},
		{http.MethodPost, "/api/sync/events", `{}`, http.StatusCreated, `"ingested"`},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code != test.status || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}

func TestReplicationHandlerValidatesQueryBounds(t *testing.T) {
	handler := NewReplicationHandler(replicationSourceStub{})
	for _, path := range []string{
		"/api/replication/events?limit=-1",
		"/api/sync/events?limit=nope",
		"/api/sync/events?waitMs=30001",
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d", path, response.Code)
		}
	}
}
