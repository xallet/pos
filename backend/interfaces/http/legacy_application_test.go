package httpinterface

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRetiredApplicationHandlerPointsToPockets(t *testing.T) {
	response := httptest.NewRecorder()
	NewRetiredApplicationHandler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/applications", nil))
	if response.Code != http.StatusGone {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusGone)
	}
	if !strings.Contains(response.Body.String(), `"replacement":"/api/pockets"`) {
		t.Fatalf("migration response = %s", response.Body.String())
	}
}
