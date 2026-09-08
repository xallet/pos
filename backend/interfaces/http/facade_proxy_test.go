package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemoteFacadeBacksV1HandlerWithTypedCalls(t *testing.T) {
	var methods []string
	caller := func(_ context.Context, method string, _ []byte) ([]byte, error) {
		methods = append(methods, method)
		switch method {
		case "v1.status":
			return json.Marshal(V1Status{Ownership: "unowned", Mode: "observe", ComputerID: "computer-one"})
		case "v1.capabilities":
			return json.Marshal([]V1Capability{{ID: "display", Status: "ready"}})
		default:
			return []byte(`null`), nil
		}
	}
	handler := NewV1Handler(NewRemoteFacade("xallet.io/api-v1", caller))

	status := httptest.NewRecorder()
	handler.ServeHTTP(status, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
	if status.Code != http.StatusOK || status.Body.String() == "" {
		t.Fatalf("status response = %d %q", status.Code, status.Body.String())
	}
	var statusEnvelope map[string]V1Status
	if err := json.Unmarshal(status.Body.Bytes(), &statusEnvelope); err != nil {
		t.Fatal(err)
	}
	if statusEnvelope["data"].ComputerID != "computer-one" {
		t.Fatalf("unexpected status envelope: %#v", statusEnvelope)
	}

	capabilities := httptest.NewRecorder()
	handler.ServeHTTP(capabilities, httptest.NewRequest(http.MethodGet, "/v1/capabilities", nil))
	if capabilities.Code != http.StatusOK {
		t.Fatalf("capabilities status = %d", capabilities.Code)
	}
	if len(methods) != 3 || methods[0] != "v1.status" || methods[1] != "v1.status" || methods[2] != "v1.capabilities" {
		t.Fatalf("facade methods = %#v", methods)
	}
}
