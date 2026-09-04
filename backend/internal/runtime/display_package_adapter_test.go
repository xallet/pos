package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	displayinternal "github.com/akive/xallet/backend/internal/display"
	displayprotocol "github.com/akive/xallet/backend/protocol/display"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingDisplayObserverPackage struct{}

func (p recordingDisplayObserverPackage) ID() string { return displayObserverPackageID }

func (p recordingDisplayObserverPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve},
	}
}

func (p recordingDisplayObserverPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p recordingDisplayObserverPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p recordingDisplayObserverPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	var request displayprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	payload, err := json.Marshal(displayprotocol.Response{
		Protocol: displayprotocol.Version, RequestID: request.RequestID, OK: true,
		Platform: "windows", Native: true, Capabilities: []string{"runtime.display.native"},
		Recording: displayprotocol.RecordingCapability{Status: "ready", Formats: []string{"mp4"}},
	})
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestObserveHostDisplayUsesSelectedOrganizerPackage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.plugins.Register(recordingDisplayObserverPackage{})

	value, err := supervisor.ObserveHostDisplay(context.Background(), time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if value.Platform != "windows" || !value.Native || value.Recording.Status != DisplayRecordingReady || len(value.Recording.Formats) != 1 {
		t.Fatalf("unexpected display observation: %+v", value)
	}
}

type recordingDisplayActionPackage struct {
	operations []string
}

func (p *recordingDisplayActionPackage) ID() string { return displayOrganizerPackageID }

func (p *recordingDisplayActionPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove},
	}
}

func (p *recordingDisplayActionPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingDisplayActionPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingDisplayActionPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	var action displayprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &action); err != nil {
		return pluginprotocol.Result{}, err
	}
	p.operations = append(p.operations, action.Operation)
	value := displayprotocol.Response{Protocol: displayprotocol.Version, RequestID: action.RequestID, OK: true, Completed: true}
	if action.Operation == displayprotocol.OperationSurfaceOpen {
		value.Surface = &displayprotocol.Surface{ID: action.SurfaceID, Placement: action.Placement, Backend: "native", Handles: map[string]string{"native.capture": "/capture"}}
	}
	if action.Operation == displayprotocol.OperationSurfaceCapture {
		value.Capture = []byte("png")
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestPackageNativeDisplayAdapterUsesTypedPersistentActions(t *testing.T) {
	packageAdapter := &recordingDisplayActionPackage{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	supervisor.SetPlugin(&recordingHostBrokerPackage{allowed: true})
	adapter := newPackageNativeDisplayAdapter(packageAdapter, packageAdapter.ID(), "node:main", supervisor)
	if adapter == nil {
		t.Fatal("expected selected display Organizer action Package")
	}
	handle, err := adapter.Open(context.Background(), displayinternal.SurfaceSpec{ID: "surface", Placement: displayinternal.SurfaceHostNative})
	if err != nil {
		t.Fatal(err)
	}
	capture, err := handle.Capture(context.Background())
	if err != nil || string(capture) != "png" {
		t.Fatalf("unexpected Package capture: %q err=%v", capture, err)
	}
	if err := handle.Input(context.Background(), NativeDisplayInput{Kind: "key", Key: "ENTER"}); err != nil {
		t.Fatal(err)
	}
	if err := handle.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(packageAdapter.operations) != 4 || packageAdapter.operations[0] != displayprotocol.OperationSurfaceOpen || packageAdapter.operations[1] != displayprotocol.OperationSurfaceCapture || packageAdapter.operations[2] != displayprotocol.OperationSurfaceInput || packageAdapter.operations[3] != displayprotocol.OperationSurfaceClose {
		t.Fatalf("unexpected display action sequence: %v", packageAdapter.operations)
	}
}

func TestPackageNativeDisplayAdapterUsesOrganizerForPermissionOnboarding(t *testing.T) {
	packageAdapter := &recordingDisplayActionPackage{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	supervisor.SetPlugin(&recordingHostBrokerPackage{allowed: true})
	adapter := newPackageNativeDisplayAdapter(packageAdapter, packageAdapter.ID(), "node:main", supervisor)
	permissionAdapter, ok := adapter.(DisplayPermissionAdapter)
	if !ok {
		t.Fatal("expected Display Organizer permission boundary")
	}
	message, err := permissionAdapter.OpenPermission(context.Background(), "windows.screen-capture")
	if err != nil || message != "" {
		t.Fatalf("unexpected permission result message=%q err=%v", message, err)
	}
	if len(packageAdapter.operations) != 1 || packageAdapter.operations[0] != displayprotocol.OperationPermissionOpen {
		t.Fatalf("unexpected permission operation sequence: %v", packageAdapter.operations)
	}
}

func TestExplicitCompositionWithoutDisplayOrganizerDoesNotOpenNativePermission(t *testing.T) {
	original := hostPermissionOpener
	called := false
	hostPermissionOpener = func(context.Context, string) (string, error) {
		called = true
		return "", nil
	}
	t.Cleanup(func() { hostPermissionOpener = original })

	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), &fakeRunner{})
	supervisor.SetDisplayPackageFallback(false)
	if _, err := supervisor.OpenDisplayPermission(context.Background(), "windows.screen-capture"); err == nil || called {
		t.Fatalf("expected explicit composition to require Display Organizer, err=%v called=%t", err, called)
	}
}
