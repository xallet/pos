package pacmanmanager

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerAdvertisesScopedCapability(t *testing.T) {
	handshake := NewHandler(Config{}).Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake})
	if !handshake.OK || handshake.Plugin == nil || handshake.Plugin.ID != DefaultPluginID {
		t.Fatalf("unexpected Pacman Manager handshake: %+v", handshake)
	}
	if len(handshake.Plugin.Provides) != 1 || handshake.Plugin.Provides[0] != "package.install.action.pacman" {
		t.Fatalf("unexpected Pacman Manager capabilities: %v", handshake.Plugin.Provides)
	}
}
