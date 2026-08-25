package runtime

import (
	"context"
	"encoding/json"
	"testing"

	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingFilesystemPackage struct{}

func (recordingFilesystemPackage) ID() string { return filesystemObserverPackageID }

func (p recordingFilesystemPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
	}
}

func (p recordingFilesystemPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p recordingFilesystemPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p recordingFilesystemPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	var request filesystemprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	payload, err := json.Marshal(filesystemprotocol.Response{
		Protocol: filesystemprotocol.Version, RequestID: request.RequestID, OK: true,
		UsedBytes: 1234, Available: true,
	})
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Status: "ready", Payload: payload}, nil
}

func TestDiskUsageRoutesThroughSelectedFilesystemOrganizer(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.filesystemPackage = recordingFilesystemPackage{}
	supervisor.SetFilesystemPackageFallback(false)
	used, available, err := supervisor.ObserveFilesystemUsage(context.Background(), "/private/path")
	if err != nil || !available || used != 1234 {
		t.Fatalf("unexpected selected filesystem observation: used=%d available=%v err=%v", used, available, err)
	}
}

func TestExplicitCompositionDisablesDirectFilesystemUsageFallback(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetFilesystemPackageFallback(false)
	used, available := supervisor.diskUsageBytes(context.Background(), DiskRecord{Placement: DiskHost, HostPath: t.TempDir()})
	if used != 0 || available {
		t.Fatalf("direct filesystem usage fallback remained enabled: used=%d available=%v", used, available)
	}
}
