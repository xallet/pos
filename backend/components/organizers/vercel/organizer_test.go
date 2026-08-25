package vercel

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerDescribesVercelOrganizer(t *testing.T) {
	response := NewHandler().Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "vercel-handshake",
		Operation: pluginprotocol.OperationHandshake, Plugin: DefaultPluginID,
	})
	if !response.OK || response.Plugin == nil {
		t.Fatalf("expected Vercel handshake descriptor: %+v", response)
	}
	if response.Plugin.ID != DefaultPluginID || len(response.Plugin.Surfaces) != 3 {
		t.Fatalf("unexpected Vercel descriptor: %+v", response.Plugin)
	}
}
