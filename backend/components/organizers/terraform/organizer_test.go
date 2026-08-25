package terraform

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerDescribesTerraformOrganizer(t *testing.T) {
	response := NewHandler().Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "terraform-handshake",
		Operation: pluginprotocol.OperationHandshake, Plugin: DefaultPluginID,
	})
	if !response.OK || response.Plugin == nil {
		t.Fatalf("expected Terraform handshake descriptor: %+v", response)
	}
	if response.Plugin.ID != DefaultPluginID || len(response.Plugin.Capabilities) != 5 {
		t.Fatalf("unexpected Terraform descriptor: %+v", response.Plugin)
	}
}
