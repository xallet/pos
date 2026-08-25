package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingLifecyclePackage struct {
	IDValue  string
	stopCall int
}

func (p *recordingLifecyclePackage) ID() string { return p.IDValue }

func (p *recordingLifecyclePackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityHealth},
	}
}

func (p *recordingLifecyclePackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingLifecyclePackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingLifecyclePackage) Start(context.Context) error { return nil }

func (p *recordingLifecyclePackage) Stop(context.Context) error {
	p.stopCall++
	return nil
}

func (p *recordingLifecyclePackage) Restart(context.Context) error { return nil }

func (p *recordingLifecyclePackage) CheckHealth(context.Context) (PluginLifecycleState, error) {
	return p.LifecycleState(), nil
}

func (p *recordingLifecyclePackage) LifecycleState() PluginLifecycleState {
	return PluginLifecycleState{PluginID: p.ID(), Version: "0.1.0", Status: PluginStatusReady, Ready: true, Health: "healthy"}
}

type recordingManagerPackage struct {
	*recordingLifecyclePackage
}

func (p *recordingManagerPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{pluginprotocol.CapabilityHealth},
	}
}

type recordingLifecycleWorkerPackage struct {
	*recordingWorkerPackage
	startCalls int
	stopCalls  int
}

func (p *recordingLifecycleWorkerPackage) Start(context.Context) error {
	p.startCalls++
	return nil
}

func (p *recordingLifecycleWorkerPackage) Stop(context.Context) error {
	p.stopCalls++
	return nil
}

func (p *recordingLifecycleWorkerPackage) Restart(context.Context) error { return nil }

func (p *recordingLifecycleWorkerPackage) CheckHealth(context.Context) (PluginLifecycleState, error) {
	return p.LifecycleState(), nil
}

func (p *recordingLifecycleWorkerPackage) LifecycleState() PluginLifecycleState {
	return PluginLifecycleState{PluginID: p.ID(), Version: "0.1.0", Status: PluginStatusReady, Ready: true, Health: "healthy"}
}

func TestSupervisorShutdownStopsLifecyclePackages(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	first := &recordingLifecyclePackage{IDValue: "xallet.io/first"}
	second := &recordingLifecyclePackage{IDValue: "xallet.io/second"}
	supervisor.SetPlugin(first)
	supervisor.SetPlugin(second)

	if err := supervisor.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if first.stopCall != 1 || second.stopCall != 1 {
		t.Fatalf("Shutdown did not stop every lifecycle Package: first=%d second=%d", first.stopCall, second.stopCall)
	}
}

func TestStopPluginQuarantinesAndAuditsItsWorkers(t *testing.T) {
	store, control := newRoutingTestStore(t)
	if _, err := control.PutEntity(EntityInput{ID: "entity-plugin-lifecycle", DisplayName: "Package lifecycle"}); err != nil {
		t.Fatal(err)
	}
	load := Manifest{
		ID: "plugin-worker-load", ServiceID: "plugin-worker", WorkerID: "worker:plugin-lifecycle",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverProcess, Package: "xallet.io/script-runner", PluginVersion: "0.1.0",
		}}},
	}
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	store.SetDesiredStatus(load.ID, StatusRunning)
	store.SetStatus(load.ID, StatusRunning, "Worker is running")

	worker := &recordingLifecycleWorkerPackage{recordingWorkerPackage: &recordingWorkerPackage{}}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetPlugin(worker)
	if err := supervisor.StopPlugin(context.Background(), worker.ID()); err != nil {
		t.Fatalf("stop Worker Package: %v", err)
	}
	state, found := store.Get(load.ID)
	if !found || !state.Reconcile.Quarantined || state.DesiredStatus != StatusRunning || state.Status != StatusFailed {
		t.Fatalf("stopped Worker Package did not quarantine its Worker: found=%t state=%+v", found, state)
	}
	if worker.stopCalls != 1 || len(worker.invocations) != 1 || worker.invocations[0].Operation != pluginprotocol.OperationRemove {
		t.Fatalf("stopping Package did not stop its Worker first: stopCalls=%d invocations=%+v", worker.stopCalls, worker.invocations)
	}

	audit, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	if !containsPackageLifecycleAudit(audit, "PACKAGE_STOPPED", worker.ID()) {
		t.Fatalf("Package stop was not audited: %+v", audit)
	}
	if err := supervisor.StartPlugin(context.Background(), worker.ID()); err != nil {
		t.Fatalf("restart Worker Package: %v", err)
	}
	state, _ = store.Get(load.ID)
	if state.Reconcile.Quarantined || state.DesiredStatus != StatusRunning || worker.startCalls != 1 {
		t.Fatalf("started Worker Package did not resume its Worker intent: state=%+v startCalls=%d", state, worker.startCalls)
	}
	if !containsPackageLifecycleAudit(auditEntries(t, control), "PACKAGE_STARTED", worker.ID()) {
		t.Fatalf("Package start was not audited")
	}
}

func TestRemovingManagerPackageKeepsKernelHealthy(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	manager := &recordingManagerPackage{recordingLifecyclePackage: &recordingLifecyclePackage{IDValue: "xallet.io/oci-manager"}}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	supervisor.SetPlugin(manager)
	manifest := PluginManifest{
		ID: manager.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{"health"}, Provides: []string{"container.lifecycle"},
	}
	if err := supervisor.ApplyPluginComposition(context.Background(), []PluginManifest{manifest}); err != nil {
		t.Fatalf("select Manager Package: %v", err)
	}
	if err := supervisor.ApplyPluginComposition(context.Background(), nil); err != nil {
		t.Fatalf("remove Manager Package: %v", err)
	}
	if manager.stopCall != 1 || len(supervisor.ActivePluginManifests()) != 0 {
		t.Fatalf("Manager Package was not removed cleanly: stopCalls=%d active=%+v", manager.stopCall, supervisor.ActivePluginManifests())
	}
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("kernel health failed after Manager removal: status=%d body=%s", response.Code, response.Body.String())
	}
}

func auditEntries(t *testing.T, control *ControlPlane) []AuditEntry {
	t.Helper()
	entries, err := control.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func containsPackageLifecycleAudit(entries []AuditEntry, kind, packageID string) bool {
	for _, entry := range entries {
		if entry.Kind == kind && entry.ResourceID == packageID {
			return true
		}
	}
	return false
}
