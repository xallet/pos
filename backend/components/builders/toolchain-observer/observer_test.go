package toolchainobserver

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	"github.com/akive/xallet/backend/protocol/plugin"
)

type fakeRunner struct {
	output []byte
	err    error
}

func (r fakeRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return r.output, r.err
}

func TestHandlerObservesNormalizedBuilderPackages(t *testing.T) {
	handler := NewHandler(Config{
		Candidates: []Candidate{
			{ID: "go", Name: "Go", Kind: "toolchain", Commands: []string{"go"}, VersionArgs: []string{"version"}, Capabilities: []string{"build.go"}},
			{ID: "missing", Name: "Missing", Commands: []string{"missing"}},
		},
		LookPath: func(command string) (string, error) {
			if command == "go" {
				return "/private/path/go", nil
			}
			return "", errors.New("not found")
		},
		Runner: fakeRunner{output: []byte("go version go1.24.0 darwin/arm64\nprivate/path")},
	})
	response := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "observe-1", Operation: pluginprotocol.OperationObserve, Plugin: DefaultPluginID, Kind: pluginprotocol.KindPackage})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("expected observation response: %+v", response)
	}
	packages := response.Result.Observation.Packages
	if len(packages) != 1 || packages[0].ID != "package:toolchain/go" || packages[0].Version != "go version go1.24.0 darwin/arm64" {
		t.Fatalf("unexpected normalized Packages: %+v", packages)
	}
	if packages[0].Ready != true || packages[0].Status != "ready" || packages[0].Health != "healthy" {
		t.Fatalf("unexpected package readiness: %+v", packages[0])
	}
	if packages[0].SourceKind != "toolchain" || len(packages[0].Roles) != 1 || packages[0].Roles[0] != "builder" {
		t.Fatalf("unexpected package classification: %+v", packages[0])
	}
	if response.Result.Output != "" {
		t.Fatalf("raw probe output crossed observation boundary: %q", response.Result.Output)
	}
}

func TestHandlerDescriptorAndHealth(t *testing.T) {
	handler := NewHandler(Config{})
	handshake := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake})
	if !handshake.OK || handshake.Plugin == nil || handshake.Plugin.Roles[0] != "builder" {
		t.Fatalf("unexpected descriptor: %+v", handshake)
	}
	health := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "health-1", Operation: pluginprotocol.OperationHealth, Plugin: DefaultPluginID, Kind: pluginprotocol.KindPackage})
	if !health.OK || health.Result == nil || health.Result.Status != "healthy" {
		t.Fatalf("unexpected health response: %+v", health)
	}
}

func TestHandlerWithoutCandidatesDoesNotBundleToolchainFamilies(t *testing.T) {
	handler := NewHandler(Config{
		LookPath: func(string) (string, error) { return "/private/tool", nil },
		Runner:   fakeRunner{output: []byte("tool 1.0.0")},
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "observe-empty-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindPackage,
	})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("expected empty observation response: %+v", response)
	}
	if len(response.Result.Observation.Packages) != 0 {
		t.Fatalf("generic observer unexpectedly bundled toolchain families: %+v", response.Result.Observation.Packages)
	}
}

func TestHandlerObservesServiceCandidateFromTypedIntent(t *testing.T) {
	handler := NewHandler(Config{
		Candidates: nil,
		LookPath: func(command string) (string, error) {
			if command == "acme" {
				return "acme", nil
			}
			return "", errors.New("not found")
		},
		Runner: fakeRunner{output: []byte("acme 2.1.0\nprivate output")},
	})
	input := builderprotocol.NewRequest("observe-service-1", builderprotocol.Candidate{
		ID: "acme-service", PackageID: "package:service/acme-service", Name: "Acme CLI", Kind: "service",
		Commands: []string{"acme"}, VersionArgs: []string{"--version"}, Capabilities: []string{"runtime.acme"},
	})
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-service-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindPackage, Intent: payload,
	})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("expected service observation response: %+v", response)
	}
	packages := response.Result.Observation.Packages
	if len(packages) != 1 || packages[0].ID != "package:service/acme-service" || packages[0].Capabilities[0] != "runtime.acme" {
		t.Fatalf("unexpected service Builder Package: %+v", packages)
	}
	if packages[0].SourceKind != "service" || len(packages[0].Roles) != 1 || packages[0].Roles[0] != "builder" {
		t.Fatalf("unexpected service Builder Package classification: %+v", packages[0])
	}
}
