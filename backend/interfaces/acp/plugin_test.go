package acp

import (
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestDescriptorDeclaresInterfaceBoundaryAndWorkerRole(t *testing.T) {
	descriptor := Descriptor()
	if descriptor.ID != PluginID || descriptor.Version != PluginVersion {
		t.Fatalf("unexpected ACP descriptor identity: %+v", descriptor)
	}
	if len(descriptor.Roles) != 1 || descriptor.Roles[0] != "worker" {
		t.Fatalf("unexpected ACP Package roles: %v", descriptor.Roles)
	}
	if len(descriptor.Kinds) != 1 || descriptor.Kinds[0] != pluginprotocol.KindInterface {
		t.Fatalf("unexpected ACP invocation kinds: %v", descriptor.Kinds)
	}
	if err := descriptor.Validate(); err != nil {
		t.Fatalf("ACP descriptor should validate: %v", err)
	}
}

func TestHandlePluginRequestRejectsNonInterfaceKind(t *testing.T) {
	response := HandlePluginRequest(pluginprotocol.Request{
		Protocol:  pluginprotocol.Version,
		RequestID: "apply",
		Operation: pluginprotocol.OperationApply,
		Plugin:    PluginID,
		Kind:      pluginprotocol.KindManager,
	})
	if response.OK || response.Error == "" {
		t.Fatalf("expected non-interface rejection, got %#v", response)
	}
}
