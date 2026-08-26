package clangbuilder

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerDescriptorUsesClangObservationScope(t *testing.T) {
	response := NewHandler(Config{}).Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake,
	})
	if !response.OK || response.Plugin == nil {
		t.Fatalf("expected handshake response: %+v", response)
	}
	if response.Plugin.ID != DefaultPluginID || len(response.Plugin.Provides) != 1 || response.Plugin.Provides[0] != "builder.observe.clang" {
		t.Fatalf("unexpected Clang Builder descriptor: %+v", response.Plugin)
	}
}
