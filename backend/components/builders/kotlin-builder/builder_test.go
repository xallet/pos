package kotlinbuilder

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerDescriptorUsesKotlinObservationScope(t *testing.T) {
	response := NewHandler(Config{}).Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake,
	})
	if !response.OK || response.Plugin == nil {
		t.Fatalf("expected handshake response: %+v", response)
	}
	if response.Plugin.ID != DefaultPluginID || len(response.Plugin.Provides) != 1 || response.Plugin.Provides[0] != "builder.observe.kotlin" {
		t.Fatalf("unexpected Kotlin Builder descriptor: %+v", response.Plugin)
	}
}
