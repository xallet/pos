package aptmanager

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerAdvertisesOnlyScopedAPTCapability(t *testing.T) {
	handshake := NewHandler(Config{}).Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake,
	})
	if !handshake.OK || handshake.Plugin == nil || handshake.Plugin.ID != DefaultPluginID {
		t.Fatalf("unexpected APT Manager handshake: %+v", handshake)
	}
	if len(handshake.Plugin.Provides) != 1 || handshake.Plugin.Provides[0] != "package.install.action.apt" {
		t.Fatalf("unexpected APT Manager capabilities: %v", handshake.Plugin.Provides)
	}
}
