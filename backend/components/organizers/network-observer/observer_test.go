package networkobserver

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	networkprotocol "github.com/akive/xallet/backend/protocol/network"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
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
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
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
