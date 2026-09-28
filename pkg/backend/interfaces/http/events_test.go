package httpinterface

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type eventSourceStub struct{ err error }

func (stub eventSourceStub) ListEvents(context.Context, int) (json.RawMessage, error) {
	if stub.err != nil {
		return nil, stub.err
	}
	return json.RawMessage(`{"events":[{"id":"event-1"}]}`), nil
}

func (stub eventSourceStub) IngestEvent(_ context.Context, adapterID string, body json.RawMessage) (EventResponse, error) {
	if stub.err != nil {
		return EventResponse{}, stub.err
	}
	if adapterID == "" || !strings.Contains(string(body), `"provider"`) {
		return EventResponse{Payload: json.RawMessage(`{"error":"invalid"}`), Status: http.StatusBadRequest}, nil
	}
	return EventResponse{Payload: json.RawMessage(`{"id":"event-1"}`), Status: http.StatusCreated}, nil
}

func (stub eventSourceStub) CanonicalEvents(context.Context, string, int) (EventResponse, error) {
	if stub.err != nil {
		return EventResponse{}, stub.err
	}
	return EventResponse{Payload: json.RawMessage(`{"events":[]}`), Status: http.StatusOK}, nil
}

func TestEventHandlerOwnsGeneralAndAdapterEventRoutes(t *testing.T) {
	handler := NewEventHandler(eventSourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/events?limit=2", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"event-1"`) {
		t.Fatalf("list response: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/adapters/telegram/events", strings.NewReader(`{"provider":"telegram"}`)))
	if response.Code != http.StatusCreated || !strings.Contains(response.Body.String(), `"event-1"`) {
		t.Fatalf("adapter response: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/canonical-events", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"events"`) {
		t.Fatalf("canonical response: %d %s", response.Code, response.Body.String())
	}
}

func TestEventHandlerRejectsMalformedPathsAndLimits(t *testing.T) {
	handler := NewEventHandler(eventSourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/adapters/telegram/other", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("malformed path status: %d", response.Code)
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/events?limit=nope", nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid limit status: %d", response.Code)
	}
}

func TestEventHandlerMapsSourceFailure(t *testing.T) {
	handler := NewEventHandler(eventSourceStub{err: errors.New("event source unavailable")})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/events", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("source failure status: %d", response.Code)
	}
}
