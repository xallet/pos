package applicationgateway

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"testing"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	gateprotocol "github.com/xallet/xallet/protocol/gateway"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	"github.com/xallet/xallet/sdk/hostpermit"
)

func TestHandlerPreparesActivatesAndForwardsThroughPermittedRoute(t *testing.T) {
	now := time.Now().UTC()
	handler := NewHandler(Config{Now: func() time.Time { return now }})
	prepare := gatewayPluginRequest(t, "gateway:prepare", gateprotocol.Request{
		Protocol: gateprotocol.Version, RequestID: "gateway:prepare", Operation: gateprotocol.OperationPrepare, ApplicationID: "pocket:one",
		Routes: []gateprotocol.Route{{ServiceID: "api", Endpoint: "http", Protocol: "http", Visibility: "application", Replicas: 1}},
	}, []string{"gateway.application", "gateway.application.listen", string(hostprotocol.CapabilityNetworkListen)})
	prepare.HostDecisions = append(prepare.HostDecisions,
		gatewayPermit(t, prepare, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: 0, Scope: hostprotocol.NetworkScopeApplication}
		}),
		gatewayPermit(t, prepare, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "127.0.0.1", Port: 0, Scope: hostprotocol.NetworkScopeApplication}
		}),
	)
	prepared := decodeGatewayResult(t, prepare, handler.HandleContext(context.Background(), prepare))
	if len(prepared.Routes) != 1 || prepared.Routes[0].GatewayPort == 0 || len(prepared.Routes[0].BackendPorts) != 1 {
		t.Fatalf("gateway did not allocate route ports: %+v", prepared)
	}
	backendPort := prepared.Routes[0].BackendPorts[0]
	upstream, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(backendPort)))
	if err != nil {
		t.Fatal(err)
	}
	defer upstream.Close()
	upstreamRead := make(chan string, 1)
	go func() {
		connection, acceptErr := upstream.Accept()
		if acceptErr != nil {
			return
		}
		defer connection.Close()
		_ = connection.SetDeadline(time.Now().Add(time.Second))
		buffer := make([]byte, 64)
		count, _ := connection.Read(buffer)
		upstreamRead <- string(buffer[:count])
		_, _ = connection.Write([]byte("pong"))
	}()

	activateInput := gateprotocol.Request{
		Protocol: gateprotocol.Version, RequestID: "gateway:activate", Operation: gateprotocol.OperationActivate, ApplicationID: "pocket:one",
		Routes: []gateprotocol.Route{{ServiceID: "api", Endpoint: "http", Protocol: "http", Visibility: "application", GatewayPort: prepared.Routes[0].GatewayPort, BackendPorts: []int{backendPort}, Replicas: 1}},
	}
	activate := gatewayPluginRequest(t, "gateway:activate", activateInput, []string{"gateway.application", string(hostprotocol.CapabilityNetworkConnect)})
	activate.HostDecisions = []hostprotocol.EnforcementDecision{gatewayPermit(t, activate, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &hostprotocol.NetworkIntent{Operation: "connect", Protocol: "tcp", Host: "127.0.0.1", Port: backendPort}
	})}
	active := decodeGatewayResult(t, activate, handler.HandleContext(context.Background(), activate))
	if !active.Running {
		t.Fatalf("gateway did not activate: %+v", active)
	}

	connection, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(prepared.Routes[0].GatewayPort)), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(time.Second))
	if _, err := connection.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buffer := make([]byte, 16)
	count, err := connection.Read(buffer)
	if err != nil {
		t.Fatal(err)
	}
	if string(buffer[:count]) != "pong" {
		t.Fatalf("gateway response = %q", buffer[:count])
	}
	select {
	case value := <-upstreamRead:
		if value != "ping" {
			t.Fatalf("upstream input = %q", value)
		}
	case <-time.After(time.Second):
		t.Fatal("gateway did not forward to the permitted upstream")
	}

	observe := gatewayPluginRequest(t, "gateway:observe", gateprotocol.NewRequest("gateway:observe", gateprotocol.OperationObserve, "pocket:one"), []string{"gateway.application"})
	observation := decodeGatewayResult(t, observe, handler.HandleContext(context.Background(), observe))
	if len(observation.Events) == 0 || observation.Routes[0].Connections != 1 {
		t.Fatalf("gateway observation omitted forwarding facts: %+v", observation)
	}
}

func TestHandlerFailsClosedWhenUpstreamPermitExpires(t *testing.T) {
	now := time.Now().UTC()
	handler := NewHandler(Config{Now: func() time.Time { return now }})
	prepareInput := gateprotocol.Request{
		Protocol: gateprotocol.Version, RequestID: "gateway:prepare-expired", Operation: gateprotocol.OperationPrepare, ApplicationID: "pocket:expired",
		Routes: []gateprotocol.Route{{ServiceID: "api", Endpoint: "tcp", Protocol: "tcp", Visibility: "application", Replicas: 1}},
	}
	prepare := gatewayPluginRequest(t, "gateway:prepare-expired", prepareInput, []string{"gateway.application", "gateway.application.listen", string(hostprotocol.CapabilityNetworkListen)})
	prepare.HostDecisions = []hostprotocol.EnforcementDecision{
		gatewayPermit(t, prepare, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "0.0.0.0", Port: 0, Scope: hostprotocol.NetworkScopeApplication}
		}),
		gatewayPermit(t, prepare, hostprotocol.CapabilityNetworkListen, func(value *hostprotocol.EnforcementRequest) {
			value.Network = &hostprotocol.NetworkIntent{Operation: "listen", Protocol: "tcp", Host: "127.0.0.1", Port: 0, Scope: hostprotocol.NetworkScopeApplication}
		}),
	}
	prepared := decodeGatewayResult(t, prepare, handler.Handle(prepare))
	backendPort := prepared.Routes[0].BackendPorts[0]
	activateInput := gateprotocol.Request{
		Protocol: gateprotocol.Version, RequestID: "gateway:activate-expired", Operation: gateprotocol.OperationActivate, ApplicationID: "pocket:expired",
		Routes: []gateprotocol.Route{{ServiceID: "api", Endpoint: "tcp", Protocol: "tcp", Visibility: "application", GatewayPort: prepared.Routes[0].GatewayPort, BackendPorts: []int{backendPort}, Replicas: 1}},
	}
	activate := gatewayPluginRequest(t, "gateway:activate-expired", activateInput, []string{"gateway.application", string(hostprotocol.CapabilityNetworkConnect)})
	activate.HostDecisions = []hostprotocol.EnforcementDecision{gatewayPermit(t, activate, hostprotocol.CapabilityNetworkConnect, func(value *hostprotocol.EnforcementRequest) {
		value.Network = &hostprotocol.NetworkIntent{Operation: "connect", Protocol: "tcp", Host: "127.0.0.1", Port: backendPort}
	})}
	_ = decodeGatewayResult(t, activate, handler.Handle(activate))
	now = now.Add(time.Minute)
	connection, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(prepared.Routes[0].GatewayPort)), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	_ = connection.SetDeadline(time.Now().Add(150 * time.Millisecond))
	_, _ = connection.Write([]byte("blocked"))
	if _, err := connection.Read(make([]byte, 1)); err == nil {
		t.Fatal("expired upstream permit unexpectedly allowed a forwarded connection")
	}
	observe := gatewayPluginRequest(t, "gateway:observe-expired", gateprotocol.NewRequest("gateway:observe-expired", gateprotocol.OperationObserve, "pocket:expired"), []string{"gateway.application"})
	observation := decodeGatewayResult(t, observe, handler.Handle(observe))
	if observation.Routes[0].DialFailures == 0 {
		t.Fatalf("expired permit was not counted as a failed upstream attempt: %+v", observation)
	}
}

func gatewayPluginRequest(t *testing.T, requestID string, input gateprotocol.Request, capabilities []string) pluginprotocol.Request {
	t.Helper()
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: requestID, Operation: pluginOperation(input.Operation),
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, NodeID: "node:main", Kind: pluginprotocol.KindOrganizer,
		PocketID: input.ApplicationID, ItemID: "gateway", LoadID: "gateway:" + input.ApplicationID, Intent: payload,
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: requestID, Decision: packageprotocol.AuthorizationApproved,
			Action: pluginOperation(input.Operation), Capability: "organizer." + pluginOperation(input.Operation),
			PackageID: DefaultPluginID, NodeID: "node:main", PocketID: input.ApplicationID, ItemID: "gateway",
			CapabilityContext: append([]string(nil), capabilities...),
		},
	}
}

func gatewayPermit(t *testing.T, request pluginprotocol.Request, capability hostprotocol.Capability, bind func(*hostprotocol.EnforcementRequest)) hostprotocol.EnforcementDecision {
	t.Helper()
	wanted, err := hostpermit.Request(request, capability, bind)
	if err != nil {
		t.Fatal(err)
	}
	permit, err := hostprotocol.NewCapabilityPermit(wanted, time.Now().UTC(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: wanted.RequestID, Capability: capability,
		Allowed: true, Code: "host.network.allowed", Reason: "allowed", EnforcedAt: time.Now().UTC(), Permit: &permit,
	}
}

func decodeGatewayResult(t *testing.T, request pluginprotocol.Request, response pluginprotocol.Response) gateprotocol.Response {
	t.Helper()
	if err := pluginprotocol.ValidateResponse(request, response); err != nil {
		t.Fatalf("invalid plugin response: %v (%+v)", err, response)
	}
	if !response.OK || response.Result == nil {
		t.Fatalf("gateway request failed: %+v", response)
	}
	var result gateprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &result); err != nil {
		t.Fatal(err)
	}
	if err := result.Validate(gatewayInput(t, request)); err != nil {
		t.Fatalf("invalid gateway response: %v (%+v)", err, result)
	}
	return result
}

func gatewayInput(t *testing.T, request pluginprotocol.Request) gateprotocol.Request {
	t.Helper()
	var input gateprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		t.Fatal(err)
	}
	return input
}

func pluginOperation(operation string) string {
	switch operation {
	case gateprotocol.OperationObserve:
		return pluginprotocol.OperationObserve
	case gateprotocol.OperationStop:
		return pluginprotocol.OperationRemove
	default:
		return pluginprotocol.OperationApply
	}
}
