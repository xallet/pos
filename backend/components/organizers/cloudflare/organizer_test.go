package cloudflare

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerDescribesCloudflareOrganizer(t *testing.T) {
	response := NewHandler().Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "cloudflare-handshake",
		Operation: pluginprotocol.OperationHandshake, Plugin: DefaultPluginID,
	})
	if !response.OK || response.Plugin == nil {
		t.Fatalf("expected Cloudflare handshake descriptor: %+v", response)
	}
	if response.Plugin.ID != DefaultPluginID || len(response.Plugin.Surfaces) != 3 {
		t.Fatalf("unexpected Cloudflare descriptor: %+v", response.Plugin)
	}
}
