package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingComputerObserverPackage struct {
	invocation PluginInvocation
}

func (p *recordingComputerObserverPackage) ID() string { return computerObserverPackageID }

func (p *recordingComputerObserverPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve}, Provides: []string{"computer.environment"},
	}
}

func (p *recordingComputerObserverPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingComputerObserverPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingComputerObserverPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocation = invocation
	var request computerprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	payload, err := json.Marshal(computerprotocol.Response{
		Protocol: computerprotocol.Version, RequestID: request.RequestID, OK: true,
		Schema: "xallet.computer.v1", Platform: "windows", Architecture: "amd64", Runtime: "go1.test",
		CPUCount: 8, CPUCapacity: 6.5, MemoryCapacityBytes: 1234,
		Network:    computerprotocol.Network{InterfaceCount: 2, Online: true, PrivateNetwork: true},
		ObservedAt: time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestObserveComputerUsesSelectedOrganizerPackage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	observer := &recordingComputerObserverPackage{}
	supervisor.plugins.Register(observer)
	if err := supervisor.ApplyPluginComposition(context.Background(), []PluginManifest{{
		ID: computerObserverPackageID, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces: []pluginprotocol.Surface{pluginprotocol.SurfaceObservation}, Provides: []string{"computer.environment"},
	}}); err != nil {
		t.Fatal(err)
	}

	value, err := supervisor.ObserveComputer(context.Background(), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if value.Platform != "windows" || value.CPUCapacity != 6.5 || value.MemoryCapacityBytes != 1234 || !value.Network.PrivateNetwork {
		t.Fatalf("unexpected Computer observation: %+v", value)
	}
	if observer.invocation.Operation != pluginprotocol.OperationObserve || observer.invocation.Kind != pluginprotocol.KindOrganizer {
		t.Fatalf("Computer observation escaped Organizer boundary: %+v", observer.invocation)
	}
}

func TestObserveComputerDoesNotReenterReconcileLock(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	observer := &recordingComputerObserverPackage{}
	supervisor.plugins.Register(observer)
	if err := supervisor.ApplyPluginComposition(context.Background(), []PluginManifest{{
		ID: computerObserverPackageID, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces: []pluginprotocol.Surface{pluginprotocol.SurfaceObservation}, Provides: []string{"computer.environment"},
	}}); err != nil {
		t.Fatal(err)
	}

	supervisor.reconcileMu.Lock()
	finished := make(chan error, 1)
	go func() {
		_, err := supervisor.ObserveComputer(context.Background(), time.Now().UTC())
		finished <- err
	}()
	select {
	case err := <-finished:
		supervisor.reconcileMu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		supervisor.reconcileMu.Unlock()
		t.Fatal("Computer observation re-entered the reconciliation lock")
	}
}

func TestExplicitCompositionWithoutComputerObserverDoesNotProbeHostDirectly(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetComputerPackageFallback(false)
	if _, err := supervisor.ObserveComputer(context.Background(), time.Now().UTC()); err == nil {
		t.Fatal("expected missing Computer Observer Package")
	}
}

func TestRuntimeInventoryDoesNotUseComputerFallbackInExplicitComposition(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-computer-observer", DisplayName: "Computer Observer"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	control.SetComputerPackageFallback(false)
	supervisor.SetComputerPackageFallback(false)

	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if inventory.Computer.CPUCount != 0 || inventory.Computer.MemoryCapacityBytes != 0 || inventory.Computer.Network.Online {
		t.Fatalf("explicit composition used the direct Computer probe: %+v", inventory.Computer)
	}
}
