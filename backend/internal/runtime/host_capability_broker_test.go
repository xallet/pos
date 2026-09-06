package runtime

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingHostBrokerPackage struct {
	allowed  bool
	requests []hostprotocol.EnforcementRequest
}

func (p *recordingHostBrokerPackage) ID() string { return hostBrokerPackageID }

func (p *recordingHostBrokerPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityHealth},
		Provides:     []string{"host.capability.enforce", string(hostprotocol.CapabilityProcessSpawn)},
	}
}

func (p *recordingHostBrokerPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingHostBrokerPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingHostBrokerPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	var request hostprotocol.EnforcementRequest
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	p.requests = append(p.requests, request)
	code, reason := "host.capability.denied", "Host policy denied this capability"
	if p.allowed {
		code, reason = "host.capability.allowed", "Host policy allowed this capability"
	}
	decision := hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Capability: request.Capability,
		Allowed: p.allowed, Code: code, Reason: reason, EnforcedAt: time.Now().UTC(),
	}
	if p.allowed {
		permit, permitErr := hostprotocol.NewCapabilityPermit(request, time.Now().UTC(), time.Minute)
		if permitErr != nil {
			return pluginprotocol.Result{}, permitErr
		}
		if request.Capability == hostprotocol.CapabilityProcessSpawn {
			permit.NativeTarget = filepath.Join("/private", filepath.Base(request.Process.Command))
			permit.NativeWorkDir = request.Process.WorkDir
		}
		if request.Capability == hostprotocol.CapabilityFilesystemRead || request.Capability == hostprotocol.CapabilityFilesystemWrite {
			permit.NativeTarget = filepath.Clean(request.Filesystem.Path)
		}
		decision.Permit = &permit
	}
	payload, err := json.Marshal(decision)
	return pluginprotocol.Result{Status: map[bool]string{true: "allowed", false: "denied"}[p.allowed], Message: reason, Payload: payload}, err
}

type hostControlledWorkerPackage struct{ recordingWorkerPackage }

func (p *hostControlledWorkerPackage) Descriptor() pluginprotocol.Descriptor {
	descriptor := p.recordingWorkerPackage.Descriptor()
	descriptor.Permissions = []string{"process"}
	return descriptor
}

func TestWorkerHostCapabilityIsEnforcedBeforeInvocationAndAudited(t *testing.T) {
	store := newHostPolicyTestStore(t)
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-host-policy", DisplayName: "Host Policy"}); err != nil {
		t.Fatal(err)
	}
	load := hostControlledWorkerLoad(t, store)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &hostControlledWorkerPackage{}
	broker := &recordingHostBrokerPackage{allowed: true}
	supervisor.SetPlugin(worker)
	supervisor.SetPlugin(broker)

	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("start Host-controlled Worker: state=%+v err=%v", state, err)
	}
	if len(broker.requests) != 1 || len(worker.invocations) != 1 {
		t.Fatalf("expected broker then Worker invocation, broker=%d worker=%d", len(broker.requests), len(worker.invocations))
	}
	request := broker.requests[0]
	if request.Capability != hostprotocol.CapabilityProcessSpawn || request.Authorization.RequestID != load.ID+":"+pluginprotocol.OperationApply {
		t.Fatalf("unexpected Host request: %+v", request)
	}
	if request.Process == nil || request.Process.Command != "ignored" {
		t.Fatalf("Host broker did not inspect the exact Worker process intent: %+v", request.Process)
	}
	if worker.invocations[0].Authorization == nil || !worker.invocations[0].Authorization.AllowsCapability(string(hostprotocol.CapabilityProcessSpawn)) {
		t.Fatalf("Worker did not retain Host capability scope: %+v", worker.invocations[0].Authorization)
	}
	if len(worker.invocations[0].HostDecisions) != 1 || worker.invocations[0].HostDecisions[0].Permit == nil {
		t.Fatalf("Worker did not receive the Host permit: %+v", worker.invocations[0].HostDecisions)
	}
	audit, err := store.ControlPlane().ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range audit {
		if entry.Kind == "HOST_CAPABILITY_ALLOWED" && entry.ResourceID == load.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("Host capability decision was not audited: %+v", audit)
	}
}

func TestDeniedHostCapabilityBlocksWorkerBeforeNativeInvocation(t *testing.T) {
	store := newHostPolicyTestStore(t)
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-host-denied", DisplayName: "Host Denied"}); err != nil {
		t.Fatal(err)
	}
	load := hostControlledWorkerLoad(t, store)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &hostControlledWorkerPackage{}
	broker := &recordingHostBrokerPackage{allowed: false}
	supervisor.SetPlugin(worker)
	supervisor.SetPlugin(broker)

	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Status != StatusBlocked {
		t.Fatalf("expected blocked Host capability, state=%+v err=%v", state, err)
	}
	if len(worker.invocations) != 0 {
		t.Fatalf("Worker crossed native boundary after Host denial: %+v", worker.invocations)
	}
}

func newHostPolicyTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), t.TempDir()+"/state.json")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.ControlPlane().Close() })
	return store
}

func hostControlledWorkerLoad(t *testing.T, store *Store) Manifest {
	t.Helper()
	pocket, err := store.UpsertPocket(PocketInput{ID: "abababab-abab-4aba-8aba-abababababce", Items: []PocketItemInput{{
		ID: "worker", Kind: PocketItemWorker, Plugin: &PluginReference{Source: "xallet.io/script-runner"},
		Configuration: map[string]any{"command": "ignored"}, Approval: "approval:host", DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("Host-controlled Worker Load was not materialized")
	}
	return load
}
