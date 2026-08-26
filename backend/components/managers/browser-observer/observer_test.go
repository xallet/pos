package browserobserver

import (
	"errors"
	"testing"

	"github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerObservesBrowserManagerWithoutReturningLocalPaths(t *testing.T) {
	handler := NewHandler(Config{
		Candidates: []Candidate{
			{ID: "chrome", Name: "Chrome", Paths: []string{"/private/Applications/Chrome.app"}},
			{ID: "firefox", Name: "Firefox", Paths: []string{"firefox"}},
		},
		PathExists: func(path string) bool { return path == "/private/Applications/Chrome.app" },
		LookPath:   func(string) (string, error) { return "", errors.New("not found") },
	})
	response := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "observe-1", Operation: pluginprotocol.OperationObserve, Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("expected browser observation: %+v", response)
	}
	packages := response.Result.Observation.Packages
	if len(packages) != 1 || packages[0].ID != "package:manager/browser/chrome" || packages[0].Kind != "browser" {
		t.Fatalf("unexpected browser Packages: %+v", packages)
	}
	if packages[0].Status != "available" || !packages[0].Ready || response.Result.Output != "" {
		t.Fatalf("unexpected browser package boundary: %+v result=%+v", packages[0], response.Result)
	}
}

func TestHandlerObservesBundledBrowserEngineAsBuilder(t *testing.T) {
	handler := NewHandler(Config{
		Candidates: []Candidate{{ID: "google-chrome", Name: "Google Chrome", Paths: []string{"chrome"}}},
		LookPath:   func(string) (string, error) { return "/usr/bin/chrome", nil },
	})
	response := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "observe-engine-1", Operation: pluginprotocol.OperationObserve, Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("expected browser observation: %+v", response)
	}
	observation := response.Result.Observation
	if len(observation.Packages) != 2 || len(observation.Relations) != 1 {
		t.Fatalf("expected Manager, Builder, and hosts relation: packages=%+v relations=%+v", observation.Packages, observation.Relations)
	}
	var builder pluginprotocol.PackageObservation
	for _, observed := range observation.Packages {
		if observed.ID == "package:builder/browser-engine/google-chrome" {
			builder = observed
		}
	}
	if builder.ID == "" || len(builder.Roles) != 1 || builder.Roles[0] != "builder" || builder.SourceKind != "browser-engine" {
		t.Fatalf("unexpected browser Builder Package: %+v", builder)
	}
	if observation.Relations[0].From != "package:manager/browser/google-chrome" || observation.Relations[0].To != builder.ID || observation.Relations[0].Kind != "hosts" {
		t.Fatalf("unexpected browser Manager/Builder relation: %+v", observation.Relations[0])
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
