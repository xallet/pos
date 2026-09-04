package filesystemorganizer

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/hostpermit"
)

type recordingProvider struct {
	ensuredPath   string
	ensuredLabels map[string]string
	removedPath   string
}

func (p *recordingProvider) EnsureVolume(_ context.Context, path string, labels map[string]string) error {
	p.ensuredPath = path
	p.ensuredLabels = labels
	return nil
}

func (p *recordingProvider) RemoveVolume(_ context.Context, path string) error {
	p.removedPath = path
	return nil
}

func TestHandlerOwnsFilesystemVolumeOperations(t *testing.T) {
	provider := &recordingProvider{}
	handler := NewHandler(Config{Provider: provider})
	request := filesystemprotocol.NewEnsureVolumeRequest("volume-1", "/private/volume", map[string]string{"volume": "one"})
	intent, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(filesystemPluginRequest(t, "volume-1:apply", pluginprotocol.OperationApply, intent, "create", request.Path))
	if !response.OK || response.Result == nil || provider.ensuredPath != "/private/volume" || provider.ensuredLabels["volume"] != "one" {
		t.Fatalf("unexpected ensure response: %+v provider=%+v", response, provider)
	}

	remove := filesystemprotocol.NewRemoveVolumeRequest("volume-1", "/private/volume")
	intent, err = json.Marshal(remove)
	if err != nil {
		t.Fatal(err)
	}
	response = handler.Handle(filesystemPluginRequest(t, "volume-1:remove", pluginprotocol.OperationRemove, intent, "remove", remove.Path))
	if !response.OK || provider.removedPath != "/private/volume" {
		t.Fatalf("unexpected remove response: %+v provider=%+v", response, provider)
	}
}

func filesystemPluginRequest(t *testing.T, requestID, operation string, intent []byte, nativeOperation, path string) pluginprotocol.Request {
	t.Helper()
	now := time.Now().UTC()
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: requestID, Operation: operation,
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, NodeID: "node:main", LoadID: "volume-1",
		Kind: pluginprotocol.KindOrganizer, Intent: intent,
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: "volume-1", Decision: packageprotocol.AuthorizationApproved,
			Action: operation, Capability: "organizer." + operation, PackageID: DefaultPluginID, NodeID: "node:main",
			CapabilityContext: []string{string(hostprotocol.CapabilityFilesystemWrite)},
		},
	}
	bind := func(value *hostprotocol.EnforcementRequest) {
		value.Filesystem = &hostprotocol.FilesystemIntent{Operation: nativeOperation, Path: path, Recursive: true}
	}
	wanted, err := hostpermit.Request(request, hostprotocol.CapabilityFilesystemWrite, bind)
	if err != nil {
		t.Fatal(err)
	}
	permit, err := hostprotocol.NewCapabilityPermit(wanted, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	permit.NativeTarget = path
	request.HostDecisions = []hostprotocol.EnforcementDecision{{
		Protocol: hostprotocol.Version, RequestID: wanted.RequestID, Capability: wanted.Capability,
		Allowed: true, Code: "host.filesystem.allowed", Reason: "allowed", EnforcedAt: now, Permit: &permit,
	}}
	return request
}

func TestHandlerUsesCanonicalFilesystemTargetFromPermit(t *testing.T) {
	provider := &recordingProvider{}
	request := filesystemprotocol.NewEnsureVolumeRequest("volume-canonical", "/requested/through-link", nil)
	intent, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	pluginRequest := filesystemPluginRequest(t, "volume-canonical:apply", pluginprotocol.OperationApply, intent, "create", request.Path)
	pluginRequest.HostDecisions[0].Permit.NativeTarget = "/canonical/volume"

	response := NewHandler(Config{Provider: provider}).Handle(pluginRequest)
	if !response.OK {
		t.Fatalf("canonical filesystem operation failed: %+v", response)
	}
	if provider.ensuredPath != "/canonical/volume" {
		t.Fatalf("filesystem provider received %q instead of canonical permit target", provider.ensuredPath)
	}
}

func TestHandlerRejectsFilesystemPermitWithoutCanonicalTarget(t *testing.T) {
	provider := &recordingProvider{}
	request := filesystemprotocol.NewEnsureVolumeRequest("volume-uncanonical", "/requested/volume", nil)
	intent, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	pluginRequest := filesystemPluginRequest(t, "volume-uncanonical:apply", pluginprotocol.OperationApply, intent, "create", request.Path)
	pluginRequest.HostDecisions[0].Permit.NativeTarget = ""

	response := NewHandler(Config{Provider: provider}).Handle(pluginRequest)
	if response.OK || provider.ensuredPath != "" {
		t.Fatalf("filesystem operation crossed a permit without a canonical target: response=%+v provider=%+v", response, provider)
	}
}

func TestHandlerDescribesFilesystemVolumeOrganizer(t *testing.T) {
	response := NewHandler(Config{}).Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "handshake", Operation: pluginprotocol.OperationHandshake,
		Plugin: DefaultPluginID,
	})
	if !response.OK || response.Plugin == nil || response.Plugin.ID != DefaultPluginID {
		t.Fatalf("unexpected handshake response: %+v", response)
	}
	if len(response.Plugin.Surfaces) != 2 || len(response.Plugin.Provides) != 1 || response.Plugin.Provides[0] != "filesystem.volume" {
		t.Fatalf("unexpected descriptor: %+v", response.Plugin)
	}
}

func TestHandlerRejectsFilesystemMutationWithoutHostPermit(t *testing.T) {
	provider := &recordingProvider{}
	request := filesystemprotocol.NewEnsureVolumeRequest("volume-denied", "/private/volume", nil)
	intent, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response := NewHandler(Config{Provider: provider}).Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "volume-denied:apply", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, NodeID: "node:main", Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if response.OK || provider.ensuredPath != "" {
		t.Fatalf("filesystem mutation crossed a missing Host permit: response=%+v provider=%+v", response, provider)
	}
}
