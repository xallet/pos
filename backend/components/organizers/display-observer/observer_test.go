package displayobserver

import (
	"encoding/json"
	"testing"
	"time"

	displayprotocol "github.com/akive/xallet/backend/protocol/display"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerReturnsTypedDisplayObservation(t *testing.T) {
	handler := NewHandler(Config{
		OS: "windows", LookupEnv: func(key string) (string, bool) {
			if key == "SESSIONNAME" {
				return "Console", true
			}
			return "", false
		},
		LookPath: func(string) (string, error) { return "ffmpeg", nil },
		Stat:     func(string) error { return errMissing },
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "display-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	if !response.OK || response.Result == nil || response.Result.Output != "" {
		t.Fatalf("unexpected display response: %+v", response)
	}
	var value displayprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Platform != "windows" || !value.Native || value.RequestID != "display-1" || value.Recording.Status != "ready" {
		t.Fatalf("unexpected typed display observation: %+v", value)
	}
}

func TestHandlerReturnsDisplayPeripheralPacket(t *testing.T) {
	now := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	handler := NewHandler(Config{
		OS: "windows", LookupEnv: func(string) (string, bool) { return "Console", true },
		Stat: func(string) error { return errMissing }, ObservedAt: func() time.Time { return now },
	})
	input := packetprotocol.NewRequest("packets:peripheral", packetprotocol.KindPeripheral)
	payload, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "display-packet", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
	if !response.OK || response.Result == nil || response.Result.Observation == nil || len(response.Result.Observation.Packets) != 1 {
		t.Fatalf("unexpected Packet response: %+v", response)
	}
	packet := response.Result.Observation.Packets[0]
	if packet.ID != "packet:peripheral:display" || packet.Kind != packetprotocol.KindPeripheral || packet.Status != "available" {
		t.Fatalf("unexpected Peripheral Packet: %+v", packet)
	}
	if packet.Peripheral == nil || packet.Peripheral.Class != "display" || packet.Peripheral.Count != 1 {
		t.Fatalf("Peripheral Packet lost privacy-safe class summary: %+v", packet.Peripheral)
	}
}

func TestHandlerReportsUnsupportedPlatformWithoutRawDetails(t *testing.T) {
	handler := NewHandler(Config{OS: "plan9", Stat: func(string) error { return errMissing }})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "display-2", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	var value displayprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Native || value.Recording.Status != "unsupported" || value.Error != "" {
		t.Fatalf("unexpected unsupported display observation: %+v", value)
	}
}

var errMissing = errSentinel{}

type errSentinel struct{}

func (errSentinel) Error() string { return "missing" }
