package gateway

import "testing"

func TestRequestRequiresResolvedPortsForActivation(t *testing.T) {
	request := NewRequest("gateway:one", OperationActivate, "pocket:one")
	request.Routes = []Route{{ServiceID: "api", Endpoint: "http", Protocol: "http", Replicas: 1}}
	if err := request.Validate(); err == nil {
		t.Fatal("activation with unresolved ports was accepted")
	}
	request.Routes[0].GatewayPort = 18080
	request.Routes[0].BackendPorts = []int{28080}
	if err := request.Validate(); err != nil {
		t.Fatalf("resolved activation request: %v", err)
	}
}

func TestPrepareAllowsApplicationRoutePortAllocation(t *testing.T) {
	request := NewRequest("gateway:one", OperationPrepare, "pocket:one")
	request.Routes = []Route{{ServiceID: "api", Endpoint: "http", Protocol: "http", Visibility: "application", Replicas: 2}}
	if err := request.Validate(); err != nil {
		t.Fatalf("preparation request with unassigned ports: %v", err)
	}
}

func TestRequestRejectsUDPUntilTheGatewayImplementsUDPRouting(t *testing.T) {
	request := NewRequest("gateway:one", OperationPrepare, "pocket:one")
	request.Routes = []Route{{ServiceID: "api", Endpoint: "dns", Protocol: "udp", Visibility: "application", Replicas: 1}}
	if err := request.Validate(); err == nil {
		t.Fatal("TCP-only application gateway accepted a UDP route")
	}
}

func TestResponseRejectsMismatchedRequest(t *testing.T) {
	request := NewRequest("gateway:one", OperationObserve, "pocket:one")
	response := Response{Protocol: Version, RequestID: "gateway:other", OK: true}
	if err := response.Validate(request); err == nil {
		t.Fatal("mismatched response was accepted")
	}
}
