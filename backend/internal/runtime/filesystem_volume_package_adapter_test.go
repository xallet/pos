package runtime

import (
	"context"
	"encoding/json"
	"testing"

	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingFilesystemVolumePackage struct {
	path        string
	labels      map[string]string
	remove      string
	invocations []PluginInvocation
}

func (p *recordingFilesystemVolumePackage) ID() string { return filesystemVolumePackageID }

func (p *recordingFilesystemVolumePackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove},
		Provides:     []string{"filesystem.volume"},
	}
}

func (p *recordingFilesystemVolumePackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingFilesystemVolumePackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingFilesystemVolumePackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var request filesystemprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	if request.Operation == filesystemprotocol.OperationEnsureVolume {
		p.path, p.labels = request.Path, request.Labels
	} else {
		p.remove = request.Path
	}
	payload, err := json.Marshal(filesystemprotocol.Response{
		Protocol: filesystemprotocol.Version, RequestID: request.RequestID, OK: true,
	})
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Status: "ready", Payload: payload}, nil
}

func TestFilesystemVolumeAdapterUsesSelectedOrganizerPackage(t *testing.T) {
	provider := &recordingFilesystemVolumePackage{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	supervisor.SetPlugin(&recordingHostBrokerPackage{allowed: true})
	adapter := newPackageFilesystemVolumeAdapter(provider, provider.ID(), "node-local", supervisor)
	if adapter == nil {
		t.Fatal("expected filesystem volume adapter")
	}
	if err := adapter.EnsureVolume(context.Background(), "/private/volume", map[string]string{"volume": "one"}); err != nil {
		t.Fatal(err)
	}
	if provider.path != "/private/volume" || provider.labels["volume"] != "one" {
		t.Fatalf("unexpected ensure request: %+v", provider)
	}
	if err := adapter.RemoveVolume(context.Background(), "/private/volume"); err != nil {
		t.Fatal(err)
	}
	if provider.remove != "/private/volume" {
		t.Fatalf("unexpected remove request: %+v", provider)
	}
	if len(provider.invocations) != 2 || len(provider.invocations[0].HostDecisions) != 1 || len(provider.invocations[1].HostDecisions) != 1 {
		t.Fatalf("filesystem Organizer did not receive exact Host permits: %+v", provider.invocations)
	}
}

func TestExplicitCompositionDisablesDirectFilesystemVolumeFallback(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetFilesystemVolumePackageFallback(false)
	if err := supervisor.pocketController.localXSI.EnsureVolume(context.Background(), t.TempDir(), nil); err == nil {
		t.Fatal("direct filesystem volume fallback remained enabled")
	}
}

func TestConfigurePluginsBindsFilesystemVolumeOrganizer(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	provider := &recordingFilesystemVolumePackage{}
	supervisor.SetPlugin(provider)
	supervisor.SetFilesystemVolumePackageFallback(false)
	manifest := PluginManifest{
		ID: provider.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove},
		Provides:     []string{"filesystem.volume"},
	}
	if err := supervisor.ConfigurePlugins(context.Background(), t.TempDir(), []PluginManifest{manifest}); err != nil {
		t.Fatal(err)
	}
	if _, ok := supervisor.pocketController.localXSI.(*packageFilesystemVolumeAdapter); !ok {
		t.Fatalf("expected selected filesystem Organizer adapter, got %T", supervisor.pocketController.localXSI)
	}
}
