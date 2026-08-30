package httpinterface

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type legacyCatalogSourceStub struct {
	hosts       json.RawMessage
	catalog     json.RawMessage
	requestedAt string
}

func (stub *legacyCatalogSourceStub) LegacyHosts() (json.RawMessage, error) { return stub.hosts, nil }
func (stub *legacyCatalogSourceStub) LegacyCatalog(host string) (json.RawMessage, error) {
	stub.requestedAt = host
	return stub.catalog, nil
}

func TestLegacyCatalogHandlersOwnMethodsAndHostSelection(t *testing.T) {
	source := &legacyCatalogSourceStub{
		hosts:   json.RawMessage(`{"active":"desktop","hosts":["desktop"]}`),
		catalog: json.RawMessage(`[{"id":"sample"}]`),
	}
	response := httptest.NewRecorder()
	NewLegacyHostsHandler(source).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/hosts", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"active":"desktop"`) {
		t.Fatalf("hosts: %d %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	NewLegacyCatalogHandler(source).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/catalog?host=desktop", nil))
	if response.Code != http.StatusOK || source.requestedAt != "desktop" || !strings.Contains(response.Body.String(), `"sample"`) {
		t.Fatalf("catalog: %d host=%q body=%s", response.Code, source.requestedAt, response.Body.String())
	}
}
