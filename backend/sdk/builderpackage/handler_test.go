package builderpackage

import (
	"context"
	"testing"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type testVersionRunner struct{}

func (testVersionRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("Go version go1.24.0 darwin/arm64\n/private/path"), nil
}

func TestHandlerOwnsCandidateObservationWithoutPackageImports(t *testing.T) {
	handler := NewHandler(Config{
		PluginID:   "xallet.io/go-builder",
		Candidates: []Candidate{{ID: "go", Name: "Go", Kind: "toolchain", Commands: []string{"go"}, VersionArgs: []string{"version"}, Capabilities: []string{"build.go"}}},
		Provides:   []string{builderprotocol.ScopedObservationCapability("go")},
		LookPath:   func(string) (string, error) { return "/private/go", nil },
		Runner:     testVersionRunner{},
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "observe-1", Operation: pluginprotocol.OperationObserve,
		Plugin: "xallet.io/go-builder", Kind: pluginprotocol.KindPackage,
	})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("unexpected Builder Package response: %+v", response)
	}
	packages := response.Result.Observation.Packages
	if len(packages) != 1 || packages[0].ID != "package:toolchain/go" || packages[0].Version != "Go version go1.24.0 darwin/arm64" {
		t.Fatalf("unexpected normalized Builder Package: %+v", packages)
	}
}

func TestHandlerWithoutCandidateConfigDoesNotUseSDKDefaults(t *testing.T) {
	handler := NewHandler(Config{
		LookPath: func(string) (string, error) { return "/private/tool", nil },
		Runner:   testVersionRunner{},
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "observe-empty-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindPackage,
	})
	if !response.OK || response.Result == nil || response.Result.Observation == nil || len(response.Result.Observation.Packages) != 0 {
		t.Fatalf("SDK handler unexpectedly bundled candidates: %+v", response)
	}
}

func TestManifestConfigValidatesDeclarativeCandidates(t *testing.T) {
	config := ManifestConfig{
		Candidates: []Candidate{{ID: "node", Commands: []string{"node"}}},
		Provides:   []string{"builder.observe.node"},
	}
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []ManifestConfig{
		{},
		{Candidates: []Candidate{{ID: "node"}}, Provides: []string{"builder.observe.node"}},
		{Candidates: []Candidate{{ID: "node", Commands: []string{"node"}}}},
	} {
		if err := invalid.Validate(); err == nil {
			t.Fatalf("expected invalid Builder config %+v", invalid)
		}
	}
}
