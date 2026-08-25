package kubernetes

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerDescribesKubernetesOrganizer(t *testing.T) {
	response := NewHandler().Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "kubernetes-handshake",
		Operation: pluginprotocol.OperationHandshake, Plugin: DefaultPluginID,
	})
	if !response.OK || response.Plugin == nil {
		t.Fatalf("expected Kubernetes handshake descriptor: %+v", response)
	}
	if response.Plugin.ID != DefaultPluginID || len(response.Plugin.Capabilities) != 4 {
		t.Fatalf("unexpected Kubernetes descriptor: %+v", response.Plugin)
	}
}
