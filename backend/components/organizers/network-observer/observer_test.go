package networkobserver

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	networkprotocol "github.com/akive/xallet/backend/protocol/network"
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
