package httpinterface

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type pocketRouteLeaseSourceStub struct {
	exists bool
}

func (stub pocketRouteLeaseSourceStub) RouteLeases(string) ([]RouteLeaseView, error) {
	return []RouteLeaseView{{ID: "lease-one", PocketID: "pocket-one", Status: "active"}}, nil
}

func (stub pocketRouteLeaseSourceStub) PocketExists(string) bool { return stub.exists }

func TestPocketRouteLeaseHandlerScopesToPocket(t *testing.T) {
	response := httptest.NewRecorder()
	NewPocketRouteLeaseHandler(pocketRouteLeaseSourceStub{exists: true}).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/pockets/pocket-one/route-leases", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"pocketId":"pocket-one"`) {
		t.Fatalf("unexpected response: %d %s", response.Code, response.Body.String())
	}

	missing := httptest.NewRecorder()
	NewPocketRouteLeaseHandler(pocketRouteLeaseSourceStub{}).ServeHTTP(missing, httptest.NewRequest(http.MethodGet, "/api/pockets/missing/route-leases", nil))
	if missing.Code != http.StatusNotFound {
		t.Fatalf("expected missing Pocket 404, got %d", missing.Code)
	}
}
