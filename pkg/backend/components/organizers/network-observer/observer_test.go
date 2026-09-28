package networkobserver

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	packageprotocol "github.com/xallet/xallet/protocol"
	hostprotocol "github.com/xallet/xallet/protocol/host"
	networkprotocol "github.com/xallet/xallet/protocol/network"
	packetprotocol "github.com/xallet/xallet/protocol/packet"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
	"github.com/xallet/xallet/sdk/hostpermit"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(request *http.Request) (*http.Response, error) { return f(request) }

func TestHandlerReturnsTypedNetworkObservation(t *testing.T) {
	handler := NewHandler(Config{Client: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "http://localhost:9876/healthz" {
			t.Fatalf("unexpected URL %s", request.URL)
		}
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader("private body"))}, nil
	})})
	input := networkprotocol.NewRequest("network-1", "http://localhost:9876/healthz")
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(networkPluginRequest(t, input, payload))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected plugin response: %+v", response)
	}
	var observed networkprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &observed); err != nil {
		t.Fatal(err)
	}
	if observed.Protocol != networkprotocol.Version || observed.RequestID != input.RequestID || !observed.Healthy || observed.StatusCode != http.StatusNoContent {
		t.Fatalf("unexpected network observation: %+v", observed)
	}
}

func networkPluginRequest(t *testing.T, input networkprotocol.Request, payload []byte) pluginprotocol.Request {
	t.Helper()
	now := time.Now().UTC()
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, NodeID: "node:main", LoadID: input.RequestID,
		Kind: pluginprotocol.KindOrganizer, Intent: payload,
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: input.RequestID, Decision: packageprotocol.AuthorizationApproved,
			Action: pluginprotocol.OperationObserve, Capability: "organizer.observe", PackageID: DefaultPluginID, NodeID: "node:main",
			CapabilityContext: []string{string(hostprotocol.CapabilityNetworkConnect)},
		},
	}
	destination, err := hostNetworkIntent(input)
	if err != nil {
		t.Fatal(err)
	}
	bind := func(value *hostprotocol.EnforcementRequest) { value.Network = &destination }
	wanted, err := hostpermit.Request(request, hostprotocol.CapabilityNetworkConnect, bind)
	if err != nil {
		t.Fatal(err)
	}
	permit, err := hostprotocol.NewCapabilityPermit(wanted, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	request.HostDecisions = []hostprotocol.EnforcementDecision{{
		Protocol: hostprotocol.Version, RequestID: wanted.RequestID, Capability: wanted.Capability,
		Allowed: true, Code: "host.network.allowed", Reason: "allowed", EnforcedAt: now, Permit: &permit,
	}}
	return request
}

type testAddress string

func (value testAddress) Network() string { return "ip" }
func (value testAddress) String() string  { return string(value) }

func TestHandlerReturnsPrivacySafeComputerNetworkPacket(t *testing.T) {
	now := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	handler := NewHandler(Config{
		Now: func() time.Time { return now },
		Interfaces: func() ([]net.Interface, error) {
			return []net.Interface{{Name: "secret-wifi-name", Flags: net.FlagUp}}, nil
		},
		Addrs: func(net.Interface) ([]net.Addr, error) { return []net.Addr{testAddress("192.168.55.9/24")}, nil },
	})
	input := packetprotocol.NewRequest("packets:network", packetprotocol.KindNetwork)
	payload, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin:network", Operation: pluginprotocol.OperationObserve,
		Surface: pluginprotocol.SurfaceObservation, Plugin: DefaultPluginID, PackageID: DefaultPluginID,
		Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
	if !response.OK || response.Result == nil || response.Result.Observation == nil || len(response.Result.Observation.Packets) != 1 {
		t.Fatalf("unexpected Packet response: %+v", response)
	}
	packet := response.Result.Observation.Packets[0]
	if packet.ID != "packet:network:computer" || packet.Status != "available" {
		t.Fatalf("unexpected Network Packet: %+v", packet)
	}
	if packet.Network == nil || !packet.Network.Online || !packet.Network.PrivateNetwork || packet.Network.InterfaceCount != 1 {
		t.Fatalf("Network Packet lost privacy-safe connectivity summary: %+v", packet.Network)
	}
	encoded, _ := json.Marshal(response)
	if strings.Contains(string(encoded), "secret-wifi-name") || strings.Contains(string(encoded), "192.168.55.9") {
		t.Fatalf("Network Packet leaked native network detail: %s", encoded)
	}
}

func TestHandlerRejectsNonHTTPURL(t *testing.T) {
	handler := NewHandler(Config{})
	input := networkprotocol.NewRequest("network-1", "file:///tmp/private")
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
	if response.OK {
		t.Fatal("expected non-HTTP URL to be rejected")
	}
}

func TestHandlerRejectsNetworkConnectWithoutHostPermit(t *testing.T) {
	called := false
	handler := NewHandler(Config{Client: roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader(""))}, nil
	})})
	input := networkprotocol.NewRequest("network-unpermitted", "https://example.test/health")
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-unpermitted", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, NodeID: "node:main", Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
	if response.OK || called {
		t.Fatalf("network connection crossed a missing Host permit: response=%+v called=%v", response, called)
	}
}

func TestHandlerReturnsTypedTCPNetworkObservation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			connection, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			_ = connection.Close()
		}
	}()

	handler := NewHandler(Config{})
	input := networkprotocol.NewTCPRequest("network-tcp-1", listener.Addr().String())
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(networkPluginRequest(t, input, payload))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected plugin response: %+v", response)
	}
	var observed networkprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &observed); err != nil {
		t.Fatal(err)
	}
	if !observed.Healthy || observed.Message != "TCP network probe passed" || observed.StatusCode != 0 {
		t.Fatalf("unexpected TCP network observation: %+v", observed)
	}
}
