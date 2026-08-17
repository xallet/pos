package main

import (
	"testing"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

func TestACPPluginHandshakeAdvertisesOneInteropArtifact(t *testing.T) {
	response := handlePluginRequest(pluginprotocol.Request{
		Protocol:  pluginprotocol.Version,
		RequestID: "handshake",
		Operation: pluginprotocol.OperationHandshake,
	})
	if !response.OK || response.Plugin == nil {
		t.Fatalf("ACP handshake = %#v", response)
	}
	if response.Plugin.ID != pluginID || len(response.Plugin.Kinds) != 1 || response.Plugin.Kinds[0] != pluginprotocol.KindManager {
		t.Fatalf("ACP descriptor = %#v", response.Plugin)
	}
}

func TestACPPluginRejectsNonManagerRequests(t *testing.T) {
	response := handlePluginRequest(pluginprotocol.Request{
		Protocol:  pluginprotocol.Version,
		RequestID: "apply",
		Operation: pluginprotocol.OperationApply,
		Plugin:    pluginID,
		Kind:      pluginprotocol.KindContainer,
	})
	if response.OK || response.Error == "" {
		t.Fatalf("expected non-manager rejection, got %#v", response)
	}
}
