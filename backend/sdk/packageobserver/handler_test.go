package packageobserver

import (
	"errors"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerObservesRegistryConfiguredPackages(t *testing.T) {
	handler := NewHandler(Config{
		Candidates: []Candidate{{
			PackageID: "package:manager/example", Name: "Example Manager", Kind: "manager", SourceKind: "application",
			Roles: []string{"manager"}, Capabilities: []string{"example.runtime"}, Paths: []string{"example"},
		}},
		LookPath: func(path string) (string, error) {
			if path == "example" {
				return "/usr/local/bin/example", nil
			}
			return "", errors.New("not found")
		},
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "observe-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("unexpected response: %+v", response)
	}
	if len(response.Result.Observation.Packages) != 1 || response.Result.Observation.Packages[0].ID != "package:manager/example" {
		t.Fatalf("unexpected observations: %+v", response.Result.Observation.Packages)
	}
}

func TestManifestConfigRequiresCandidates(t *testing.T) {
	if err := (ManifestConfig{}).Validate(); err == nil {
		t.Fatal("expected empty Package observer config to be rejected")
	}
}
