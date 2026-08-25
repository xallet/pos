package filesystemorganizer

import (
	"context"
	"encoding/json"
	"testing"

	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingProvider struct {
	ensuredPath   string
	ensuredLabels map[string]string
	removedPath   string
}

func (p *recordingProvider) EnsureVolume(_ context.Context, path string, labels map[string]string) error {
	p.ensuredPath = path
	p.ensuredLabels = labels
	return nil
}

func (p *recordingProvider) RemoveVolume(_ context.Context, path string) error {
	p.removedPath = path
	return nil
}

func TestHandlerOwnsFilesystemVolumeOperations(t *testing.T) {
	provider := &recordingProvider{}
	handler := NewHandler(Config{Provider: provider})
	request := filesystemprotocol.NewEnsureVolumeRequest("volume-1", "/private/volume", map[string]string{"volume": "one"})
	intent, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "volume-1:apply", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if !response.OK || response.Result == nil || provider.ensuredPath != "/private/volume" || provider.ensuredLabels["volume"] != "one" {
		t.Fatalf("unexpected ensure response: %+v provider=%+v", response, provider)
	}

	remove := filesystemprotocol.NewRemoveVolumeRequest("volume-1", "/private/volume")
	intent, err = json.Marshal(remove)
	if err != nil {
		t.Fatal(err)
	}
	response = handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "volume-1:remove", Operation: pluginprotocol.OperationRemove,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if !response.OK || provider.removedPath != "/private/volume" {
		t.Fatalf("unexpected remove response: %+v provider=%+v", response, provider)
	}
}

func TestHandlerDescribesFilesystemVolumeOrganizer(t *testing.T) {
	response := NewHandler(Config{}).Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "handshake", Operation: pluginprotocol.OperationHandshake,
		Plugin: DefaultPluginID,
	})
	if !response.OK || response.Plugin == nil || response.Plugin.ID != DefaultPluginID {
		t.Fatalf("unexpected handshake response: %+v", response)
	}
	if len(response.Plugin.Surfaces) != 2 || len(response.Plugin.Provides) != 1 || response.Plugin.Provides[0] != "filesystem.volume" {
		t.Fatalf("unexpected descriptor: %+v", response.Plugin)
	}
}
