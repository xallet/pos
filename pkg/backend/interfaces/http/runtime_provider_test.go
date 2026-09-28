package httpinterface

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type runtimeProviderSourceStub struct {
	providers []RuntimeProviderView
	err       error
}

func (stub runtimeProviderSourceStub) RuntimeProviders() ([]RuntimeProviderView, error) {
	return stub.providers, stub.err
}

func TestRuntimeProviderHandlerFiltersPublicProviderViews(t *testing.T) {
	handler := NewRuntimeProviderHandler(runtimeProviderSourceStub{providers: []RuntimeProviderView{
		{
			Schema: "xallet.runtime.provider.v1", NodeID: "computer:one", ProviderID: "oci",
			Health: "healthy", Available: true, Interfaces: []string{"oci", "process"},
			Capabilities: []string{"containers"}, ObservedAt: time.Unix(1, 0).UTC(),
		},
		{
			Schema: "xallet.runtime.provider.v1", NodeID: "computer:two", ProviderID: "virtualizer",
			Health: "degraded", Available: true, Interfaces: []string{"vm"},
			Capabilities: []string{"computers"}, ObservedAt: time.Unix(2, 0).UTC(),
		},
	}})

	request := httptest.NewRequest(http.MethodGet, "/api/runtime/providers?nodeId=computer:one&interface=oci", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status: %d %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if !strings.Contains(body, `"count":1`) || !strings.Contains(body, `"providerId":"oci"`) || strings.Contains(body, `"providerId":"virtualizer"`) {
		t.Fatalf("unexpected filtered response: %s", body)
	}
}

func TestRuntimeProviderHandlerGuardsMethodAndSourceFailures(t *testing.T) {
	handler := NewRuntimeProviderHandler(runtimeProviderSourceStub{err: errors.New("source unavailable")})

	request := httptest.NewRequest(http.MethodPost, "/api/runtime/providers", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("method guard: %d", response.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/api/runtime/providers", nil)
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("source failure: %d", response.Code)
	}
}
