package httpdelivery

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	deliveryprotocol "github.com/xallet/xallet/protocol/delivery"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	"github.com/xallet/xallet/sdk/hostpermit"
	"github.com/xallet/xallet/sdk/networktarget"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestWorkerSendsOnlyKernelPreparedDelivery(t *testing.T) {
	input := deliveryInput("https://target.example/deliver")
	handler := NewHandler(Config{Client: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodPost || request.Header.Get("X-Xallet-Delivery-ID") != input.DeliveryID || request.Header.Get("X-Xallet-Signature") != input.Signature || request.Header.Get("Idempotency-Key") != input.IdempotencyKey {
			t.Fatalf("unexpected outbound request: %+v", request)
		}
		body, err := io.ReadAll(request.Body)
		if err != nil || string(body) != string(input.Envelope) {
			t.Fatalf("unexpected delivery body: %q %v", body, err)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("private response body")), Header: make(http.Header)}, nil
	})}})
	response := handler.Handle(deliveryPluginRequest(t, input))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected plugin response: %+v", response)
	}
	var delivered deliveryprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &delivered); err != nil {
		t.Fatal(err)
	}
	if !delivered.Accepted || delivered.StatusCode != http.StatusNoContent || delivered.Retryable {
		t.Fatalf("unexpected delivery result: %+v", delivered)
	}
}

func TestWorkerDoesNotReturnTargetResponseBody(t *testing.T) {
	input := deliveryInput("https://target.example/deliver")
	handler := NewHandler(Config{Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: io.NopCloser(strings.NewReader("private provider failure")), Header: make(http.Header)}, nil
	})}})
	response := handler.Handle(deliveryPluginRequest(t, input))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected plugin response: %+v", response)
	}
	if strings.Contains(response.Result.Message, "private") || strings.Contains(string(response.Result.Payload), "private") {
		t.Fatalf("provider response body leaked through Worker result: %+v", response.Result)
	}
	var delivered deliveryprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &delivered); err != nil {
		t.Fatal(err)
	}
	if delivered.Accepted || !delivered.Retryable || delivered.Message != "delivery target returned HTTP 503" {
		t.Fatalf("unexpected delivery failure: %+v", delivered)
	}
}

func TestWorkerDoesNotFollowRedirectsToAnUnpermittedDestination(t *testing.T) {
	input := deliveryInput("https://target.example/deliver")
	calls := 0
	handler := NewHandler(Config{Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{"https://other.example/deliver"}}, Body: io.NopCloser(strings.NewReader("redirect"))}, nil
	})}})
	response := handler.Handle(deliveryPluginRequest(t, input))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected plugin response: %+v", response)
	}
	if calls != 1 {
		t.Fatalf("delivery Worker followed a redirect without a permit: calls=%d", calls)
	}
	var delivered deliveryprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &delivered); err != nil {
		t.Fatal(err)
	}
	if delivered.Accepted || delivered.StatusCode != http.StatusFound || delivered.Retryable {
		t.Fatalf("unexpected redirect delivery result: %+v", delivered)
	}
}

func TestWorkerDefaultClientDoesNotInheritAnAmbientHTTPProxy(t *testing.T) {
	handler := NewHandler(Config{})
	transport, ok := handler.client.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil {
		t.Fatalf("default HTTP Delivery client can use an ambient proxy: %+v", handler.client.Transport)
	}
}

func TestWorkerRejectsAMismatchedHostPermit(t *testing.T) {
	input := deliveryInput("https://target.example/deliver")
	request := deliveryPluginRequest(t, input)
	wrong := deliveryInput("https://other.example/deliver")
	wrongRequest := deliveryPluginRequest(t, wrong)
	request.HostDecisions = wrongRequest.HostDecisions
	response := NewHandler(Config{}).Handle(request)
	if response.OK || !strings.Contains(response.Error, "Host permit") {
		t.Fatalf("expected a Host permit rejection, got %+v", response)
	}
}

func deliveryInput(endpoint string) deliveryprotocol.Request {
	return deliveryprotocol.NewSendRequest("delivery-request", endpoint, "delivery-1", "entity-1", "node-1", "signature", "idempotency-1", json.RawMessage(`{"event":"safe"}`))
}

func deliveryPluginRequest(t *testing.T, input deliveryprotocol.Request) pluginprotocol.Request {
	t.Helper()
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-request", Operation: pluginprotocol.OperationEventConsume,
		Surface: pluginprotocol.SurfaceEventConsumer, Plugin: DefaultPluginID, PackageID: DefaultPluginID,
		NodeID: "node-1", WorkerID: "worker:delivery-1", LoadID: "delivery:delivery-1", Kind: pluginprotocol.KindWorker,
		Intent: payload, Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: input.RequestID, Decision: packageprotocol.AuthorizationNotRequired,
			Action: pluginprotocol.OperationEventConsume, Capability: "worker." + pluginprotocol.OperationEventConsume,
			PackageID: DefaultPluginID, NodeID: "node-1", WorkerID: "worker:delivery-1",
			CapabilityContext: []string{"event.delivery.http", string(hostprotocol.CapabilityNetworkConnect)},
		},
	}
	destination, err := networktarget.ConnectIntent(input.Endpoint)
	if err != nil {
		t.Fatal(err)
	}
	enforcement, err := hostpermit.Request(request, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &destination
	})
	if err != nil {
		t.Fatal(err)
	}
	permit, err := hostprotocol.NewCapabilityPermit(enforcement, time.Now().UTC(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	request.HostDecisions = []hostprotocol.EnforcementDecision{{
		Protocol: hostprotocol.Version, RequestID: input.RequestID, Capability: hostprotocol.CapabilityNetworkConnect,
		Allowed: true, Code: "host.network.allowed", Reason: "network connection permitted", EnforcedAt: time.Now().UTC(), Permit: &permit,
	}}
	return request
}
