package filesystemobserver

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/filesystemprobe"
)

type fakeUsageObserver struct{}

func (fakeUsageObserver) Usage(context.Context, string) (int64, bool) { return 8192, true }

func TestHandlerReturnsOnlyTypedFilesystemUsage(t *testing.T) {
	handler := NewHandler(Config{Observer: fakeUsageObserver{}})
	input := filesystemprotocol.NewRequest("filesystem:usage", "/private/path")
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin:usage", Operation: pluginprotocol.OperationObserve,
		Surface: pluginprotocol.SurfaceObservation, Plugin: DefaultPluginID, PackageID: DefaultPluginID,
		Kind: pluginprotocol.KindOrganizer, Intent: payload,
	}
	response := handler.Handle(request)
	if !response.OK || response.Result == nil || response.Result.Output != "" {
		t.Fatalf("unexpected filesystem response: %+v", response)
	}
	var result filesystemprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &result); err != nil {
		t.Fatalf("decode filesystem response: %v", err)
	}
	if result.UsedBytes != 8192 || !result.Available || result.RequestID != input.RequestID {
		t.Fatalf("unexpected filesystem usage: %+v", result)
	}
}

func TestHandlerReturnsPrivacySafeSystemVolumePacket(t *testing.T) {
	now := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	handler := NewHandler(Config{
		SystemVolumeCapacity: func(context.Context) (filesystemprobe.VolumeCapacity, bool) {
			return filesystemprobe.VolumeCapacity{CapacityBytes: 1000, AvailableBytes: 400}, true
		},
		ObservedAt: func() time.Time { return now },
	})
	input := packetprotocol.NewRequest("packets:volume", packetprotocol.KindVolume)
	payload, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin:volume", Operation: pluginprotocol.OperationObserve,
		Surface: pluginprotocol.SurfaceObservation, Plugin: DefaultPluginID, PackageID: DefaultPluginID,
		Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
	if !response.OK || response.Result == nil || response.Result.Observation == nil || len(response.Result.Observation.Packets) != 1 {
		t.Fatalf("unexpected Packet response: %+v", response)
	}
	packet := response.Result.Observation.Packets[0]
	if packet.ID != "packet:volume:system" || packet.Kind != packetprotocol.KindVolume || packet.Status != "available" {
		t.Fatalf("unexpected Volume Packet: %+v", packet)
	}
	if packet.Volume == nil || packet.Volume.Scope != "system" || packet.Volume.CapacityBytes != 1000 || packet.Volume.AvailableBytes != 400 {
		t.Fatalf("Volume Packet lost privacy-safe capacity: %+v", packet.Volume)
	}
	encoded, _ := json.Marshal(response)
	if strings.Contains(string(encoded), "/private/") || strings.Contains(string(encoded), `C:\\Users\\`) {
		t.Fatalf("Volume Packet leaked a host path: %s", encoded)
	}
}

func TestFilesystemRequestRejectsEmptyPath(t *testing.T) {
	request := filesystemprotocol.NewRequest("request", "")
	if err := request.Validate(); err == nil {
		t.Fatal("expected empty filesystem path to fail validation")
	}
}
