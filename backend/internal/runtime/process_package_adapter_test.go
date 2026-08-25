package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	processprotocol "github.com/akive/xallet/backend/protocol/process"
)

type recordingProcessObserverPackage struct {
	invocation PluginInvocation
}

func (p *recordingProcessObserverPackage) ID() string { return processObserverPackageID }

func (p *recordingProcessObserverPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve},
	}
}

func (p *recordingProcessObserverPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingProcessObserverPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingProcessObserverPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocation = invocation
	var request processprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	payload, err := json.Marshal(processprotocol.Response{
		Protocol: processprotocol.Version, RequestID: request.RequestID, OK: true,
		Status: "complete", Count: 17,
	})
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestObserveComputerProcessesUsesSelectedOrganizerPackage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	observer := &recordingProcessObserverPackage{}
	supervisor.plugins.Register(observer)

	observedAt := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	value, err := supervisor.ObserveComputerProcesses(context.Background(), observedAt)
	if err != nil {
		t.Fatal(err)
	}
	if value.Status != "complete" || value.Count != 17 || !value.ObservedAt.Equal(observedAt) {
		t.Fatalf("unexpected process observation: %+v", value)
	}
	if observer.invocation.Kind != pluginprotocol.KindOrganizer || observer.invocation.Operation != pluginprotocol.OperationObserve {
		t.Fatalf("process observation escaped Organizer boundary: %+v", observer.invocation)
	}
}
