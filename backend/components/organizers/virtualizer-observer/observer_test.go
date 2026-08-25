package virtualizerobserver

import (
	"context"
	"testing"

	"github.com/akive/xallet/backend/protocol/plugin"
)

type fakeRunner struct{}

func (fakeRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("QEMU emulator version 9.0\n/private/qemu"), nil
}

func TestHandlerObservesVirtualizerOrganizer(t *testing.T) {
	handler := NewHandler(Config{
		Candidates: []Candidate{{ID: "qemu", Name: "QEMU", Binary: "qemu-system-aarch64", VersionArgs: []string{"--version"}, Capabilities: []string{"computer.guest.create"}}},
		LookPath:   func(string) (string, error) { return "/private/bin/qemu", nil },
		Runner:     fakeRunner{},
	})
	response := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "observe-1", Operation: pluginprotocol.OperationObserve, Plugin: DefaultPluginID, Kind: pluginprotocol.KindVirtualizer})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("expected virtualizer observation: %+v", response)
	}
	packages := response.Result.Observation.Packages
	if len(packages) != 1 || packages[0].ID != "package:virtualization/qemu" || packages[0].SourceKind != "virtualization" || packages[0].Version != "QEMU emulator version 9.0" {
		t.Fatalf("unexpected virtualizer Package: %+v", packages)
	}
	if len(packages[0].Roles) != 1 || packages[0].Roles[0] != "organizer" || response.Result.Output != "" {
		t.Fatalf("unexpected virtualizer boundary: %+v result=%+v", packages[0], response.Result)
	}
}

func TestHandlerDescriptorAndHealth(t *testing.T) {
	handler := NewHandler(Config{})
	handshake := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake})
	if !handshake.OK || handshake.Plugin == nil || handshake.Plugin.Roles[0] != "organizer" {
		t.Fatalf("unexpected descriptor: %+v", handshake)
	}
	health := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "health-1", Operation: pluginprotocol.OperationHealth, Plugin: DefaultPluginID, Kind: pluginprotocol.KindVirtualizer})
	if !health.OK || health.Result == nil || health.Result.Status != "healthy" {
		t.Fatalf("unexpected health response: %+v", health)
	}
}
