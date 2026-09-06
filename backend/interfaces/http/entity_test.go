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

type entitySourceStub struct{ err error }

func (stub entitySourceStub) GetEntity(context.Context) (InterfaceResponse, error) {
	if stub.err != nil {
		return InterfaceResponse{}, stub.err
	}
	return InterfaceResponse{Payload: json.RawMessage(`{"id":"entity-1"}`), Status: http.StatusOK}, nil
}

func (stub entitySourceStub) PutEntity(_ context.Context, body json.RawMessage) (InterfaceResponse, error) {
	if stub.err != nil {
		return InterfaceResponse{}, stub.err
	}
	return InterfaceResponse{Payload: body, Status: http.StatusOK}, nil
}

func TestEntityHandlerOwnsGetAndPut(t *testing.T) {
	handler := NewEntityHandler(entitySourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/entity", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"entity-1"`) {
		t.Fatalf("get response: %d %s", response.Code, response.Body.String())
	}
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/api/entity", strings.NewReader(`{"id":"entity-1"}`)))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"entity-1"`) {
		t.Fatalf("put response: %d %s", response.Code, response.Body.String())
	}
}

func TestEntityHandlerRejectsInvalidBodyAndSourceFailure(t *testing.T) {
	response := httptest.NewRecorder()
	NewEntityHandler(entitySourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodPut, "/api/entity", strings.NewReader("not-json")))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid body status: %d", response.Code)
	}
	response = httptest.NewRecorder()
	NewEntityHandler(entitySourceStub{err: errors.New("entity unavailable")}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/entity", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("source failure status: %d", response.Code)
	}
}
