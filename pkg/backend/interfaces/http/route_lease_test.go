package httpinterface

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type routeLeaseSourceStub struct {
	leases []RouteLeaseView
	lease  RouteLeaseView
	found  bool
	err    error
}

func (stub routeLeaseSourceStub) RouteLeases(string) ([]RouteLeaseView, error) {
	return stub.leases, stub.err
}

func (stub routeLeaseSourceStub) RouteLease(string) (RouteLeaseView, bool, error) {
	return stub.lease, stub.found, stub.err
}

func TestRouteLeaseHandlerFiltersCollectionInInterface(t *testing.T) {
	handler := NewRouteLeaseHandler(routeLeaseSourceStub{leases: []RouteLeaseView{
		{ID: "route-a", SourceNodeID: "computer:one", Status: "active", Hostname: "api.example"},
		{ID: "route-b", SourceNodeID: "computer:two", Status: "released", Hostname: "api.example"},
	}})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/route-leases?nodeId=computer:one&activeOnly=true", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status: %d %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if !strings.Contains(body, `"count":1`) || !strings.Contains(body, `"id":"route-a"`) || strings.Contains(body, `"id":"route-b"`) {
		t.Fatalf("unexpected filtered response: %s", body)
	}
}

func TestRouteLeaseHandlerHandlesDetailAndFailures(t *testing.T) {
	handler := NewRouteLeaseHandler(routeLeaseSourceStub{lease: RouteLeaseView{ID: "route-a"}, found: true})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/route-leases/route-a", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"id":"route-a"`) {
		t.Fatalf("detail: %d %s", response.Code, response.Body.String())
	}

	notFound := NewRouteLeaseHandler(routeLeaseSourceStub{})
	response = httptest.NewRecorder()
	notFound.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/route-leases/missing", nil))
	if response.Code != http.StatusNotFound {
		t.Fatalf("not found: %d", response.Code)
	}

	failing := NewRouteLeaseHandler(routeLeaseSourceStub{err: errors.New("routing unavailable")})
	response = httptest.NewRecorder()
	failing.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/route-leases", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("source failure: %d", response.Code)
	}
}
