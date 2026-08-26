package installerobserver

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/akive/xallet/backend/protocol/plugin"
)

type fakeRunner struct{}

func (fakeRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	if binary != "brew" {
		return nil, errors.New("not configured")
	}
	if len(args) == 1 && args[0] == "--version" {
		return []byte("Homebrew 4.4.0\n/private/path"), nil
	}
	return []byte("jq 1.7.1\nnode 22.0.0\n"), nil
}

func TestHandlerObservesInstallerAndInstalledPackagesWithoutRawOutput(t *testing.T) {
	handler := NewHandler(Config{
		Candidates: []Candidate{{ID: "homebrew", Name: "Homebrew", Binary: "brew", Capabilities: []string{"package.list", "package.install"}, ListArgs: []string{"list", "--versions"}, ListFormat: "whitespace"}},
		LookPath: func(binary string) (string, error) {
			if binary == "brew" {
				return "/private/path/brew", nil
			}
			return "", errors.New("not found")
		},
		Runner: fakeRunner{},
	})
	response := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "observe-1", Operation: pluginprotocol.OperationObserve, Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("expected installer observation: %+v", response)
	}
	observation := response.Result.Observation
	if len(observation.Packages) != 1 || observation.Packages[0].ID != "package:manager/homebrew" || observation.Packages[0].Version != "Homebrew 4.4.0" {
		t.Fatalf("unexpected installer Packages: %+v", observation.Packages)
	}
	if observation.Packages[0].Kind != "installer" || observation.Packages[0].SourceKind != "installer" || len(observation.Packages[0].Roles) != 1 || observation.Packages[0].Roles[0] != "manager" {
		t.Fatalf("unexpected installer Package classification: %+v", observation.Packages[0])
	}
	if len(observation.Installations) != 2 || observation.Installations[0].PackageID != "package:manager/homebrew" {
		t.Fatalf("unexpected installations: %+v", observation.Installations)
	}
	if len(observation.Relations) != 2 || observation.Relations[0].Kind != "provides" {
		t.Fatalf("unexpected relations: %+v", observation.Relations)
	}
	if response.Result.Output != "" || strings.Contains(response.Result.Message, "/private/path") {
		t.Fatalf("raw local data crossed observation boundary: %+v", response.Result)
	}
}

func TestHandlerDescriptorAndHealth(t *testing.T) {
	handler := NewHandler(Config{})
	handshake := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake})
	if !handshake.OK || handshake.Plugin == nil || handshake.Plugin.Roles[0] != "manager" {
		t.Fatalf("unexpected descriptor: %+v", handshake)
	}
	health := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "health-1", Operation: pluginprotocol.OperationHealth, Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager})
	if !health.OK || health.Result == nil || health.Result.Status != "healthy" {
		t.Fatalf("unexpected health response: %+v", health)
	}
}
