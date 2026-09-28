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

type accountSourceStub struct{ err error }

func (stub accountSourceStub) response(value string, status int) (InterfaceResponse, error) {
	if stub.err != nil {
		return InterfaceResponse{}, stub.err
	}
	return InterfaceResponse{Payload: json.RawMessage(value), Status: status}, nil
}
func (stub accountSourceStub) ListAccountLinks(context.Context) (InterfaceResponse, error) {
	return stub.response(`{"accountLinks":[]}`, http.StatusOK)
}
func (stub accountSourceStub) CreateAccountLink(context.Context, json.RawMessage) (InterfaceResponse, error) {
	return stub.response(`{"id":"account:one"}`, http.StatusCreated)
}
func (stub accountSourceStub) PatchAccountLink(context.Context, string, json.RawMessage) (InterfaceResponse, error) {
	return stub.response(`{"id":"account:one"}`, http.StatusOK)
}
func (stub accountSourceStub) ListAccountBindings(context.Context, string) (InterfaceResponse, error) {
	return stub.response(`{"bindings":[]}`, http.StatusOK)
}
func (stub accountSourceStub) CreateAccountBinding(context.Context, string, json.RawMessage) (InterfaceResponse, error) {
	return stub.response(`{"id":"binding:one"}`, http.StatusCreated)
}
func (stub accountSourceStub) PatchAccountBinding(context.Context, string, string, json.RawMessage) (InterfaceResponse, error) {
	return stub.response(`{"id":"binding:one"}`, http.StatusOK)
}

func TestAccountLinksHandlerOwnsLinkAndBindingRoutes(t *testing.T) {
	handler := NewAccountLinksHandler(accountSourceStub{})
	paths := []struct {
		method string
		path   string
		body   string
		want   string
	}{
		{http.MethodGet, "/api/account-links", "", `"accountLinks"`},
		{http.MethodPost, "/api/account-links", `{}`, `"account:one"`},
		{http.MethodPatch, "/api/account-links/account:one", `{}`, `"account:one"`},
		{http.MethodGet, "/api/account-links/account:one/bindings", "", `"bindings"`},
		{http.MethodPost, "/api/account-links/account:one/bindings", `{}`, `"binding:one"`},
		{http.MethodPatch, "/api/account-links/account:one/bindings/binding:one", `{}`, `"binding:one"`},
	}
	for _, test := range paths {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, strings.NewReader(test.body)))
		if response.Code >= 400 || !strings.Contains(response.Body.String(), test.want) {
			t.Errorf("%s %s: %d %s", test.method, test.path, response.Code, response.Body.String())
		}
	}
}

func TestAccountLinksHandlerRejectsMalformedRequests(t *testing.T) {
	handler := NewAccountLinksHandler(accountSourceStub{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/account-links", strings.NewReader("nope")))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid body status: %d", response.Code)
	}
	response = httptest.NewRecorder()
	NewAccountLinksHandler(accountSourceStub{err: errors.New("account unavailable")}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/account-links", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("source failure status: %d", response.Code)
	}
}
