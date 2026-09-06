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

type auditSourceStub struct{ err error }

func (stub auditSourceStub) ListAudit(context.Context) (json.RawMessage, error) {
	if stub.err != nil {
		return nil, stub.err
	}
	return json.RawMessage(`{"entries":[{"action":"entity.created"}]}`), nil
}

func TestAuditHandlerOwnsAuditRoute(t *testing.T) {
	response := httptest.NewRecorder()
	NewAuditHandler(auditSourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/audit", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"entity.created"`) {
		t.Fatalf("audit response: %d %s", response.Code, response.Body.String())
	}
}

func TestAuditHandlerMapsFailureAndMethods(t *testing.T) {
	handler := NewAuditHandler(auditSourceStub{err: errors.New("audit unavailable")})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/audit", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("source failure status: %d", response.Code)
	}
	response = httptest.NewRecorder()
	NewAuditHandler(auditSourceStub{}).ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/audit", nil))
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method status: %d", response.Code)
	}
}
