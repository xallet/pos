package ocioobserver

import (
	"context"
	"testing"

	"github.com/akive/xallet/backend/protocol/plugin"
)

type fakeRunner struct{}

func (fakeRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("Docker version 27.0\n/private/docker"), nil
}

func TestHandlerObservesContainerManagerPackageWithoutPaths(t *testing.T) {
	handler := NewHandler(Config{
		Candidates: []Candidate{{ID: "docker", Name: "Docker", Binary: "docker", Capabilities: []string{"oci.containers"}}},
		LookPath:   func(string) (string, error) { return "/private/bin/docker", nil },
		Runner:     fakeRunner{},
	})
	response := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "observe-1", Operation: pluginprotocol.OperationObserve, Plugin: DefaultPluginID, Kind: pluginprotocol.KindManager})
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("expected OCI observation: %+v", response)
	}
	packages := response.Result.Observation.Packages
	if len(packages) != 1 || packages[0].ID != "package:oci/docker" || packages[0].RuntimeID != "docker" || packages[0].SourceKind != "engine" {
		t.Fatalf("unexpected OCI Package: %+v", packages)
	}
	if len(packages[0].Roles) != 2 || response.Result.Output != "" {
		t.Fatalf("unexpected OCI Package boundary: %+v result=%+v", packages[0], response.Result)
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
