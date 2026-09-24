package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingWorkerPackage struct {
	invocations []PluginInvocation
	errors      []error
}

func (p *recordingWorkerPackage) ID() string { return "xallet.io/script-runner" }

func (p *recordingWorkerPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"worker"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityRemove},
	}
}

func (p *recordingWorkerPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingWorkerPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingWorkerPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	if len(p.invocations) <= len(p.errors) && p.errors[len(p.invocations)-1] != nil {
		return pluginprotocol.Result{}, p.errors[len(p.invocations)-1]
	}
	if invocation.Operation == pluginprotocol.OperationRemove {
		return pluginprotocol.Result{Status: "stopped", Message: "Worker stopped"}, nil
	}
	return pluginprotocol.Result{Status: "completed", Message: "Worker completed"}, nil
}

func TestWorkerItemSelectsPackageAndRunsThroughWorkerProtocol(t *testing.T) {
	item := PocketItem{
		ID: "script", Kind: PocketItemWorker,
		Plugin:        &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
		Configuration: map[string]any{"command": "node", "args": []any{"index.js"}},
		Approval:      "approval-1",
	}
	driver := driverForPocketItem(item)
	if driver.Kind != DriverProcess || driver.Package != "xallet.io/script-runner" || driver.Command != "node" || len(driver.Args) != 1 {
		t.Fatalf("unexpected Worker driver: %+v", driver)
	}

	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(PocketInput{ID: "abababab-abab-4aba-8aba-abababababab", Items: []PocketItemInput{{
		ID: item.ID, Kind: item.Kind, Plugin: item.Plugin, Configuration: item.Configuration,
		Approval: item.Approval, DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatalf("materialize Worker Pocket: %v", err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("Worker Load was not materialized")
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)

	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("start Worker Package: %v", err)
	}
	if state.Status != StatusStopped || state.DesiredStatus != StatusStopped {
		t.Fatalf("expected one-shot Worker completion, got %+v", state)
	}
	if len(worker.invocations) != 1 || worker.invocations[0].Kind != pluginprotocol.KindWorker || worker.invocations[0].ApprovalID != "approval-1" {
		t.Fatalf("unexpected Worker invocation: %+v", worker.invocations)
	}
	invocation := worker.invocations[0]
	if invocation.Authorization == nil || invocation.Authorization.Decision != packageprotocol.AuthorizationApproved || invocation.Authorization.PackageID != driver.Package || invocation.Authorization.WorkerID != invocation.WorkerID {
		t.Fatalf("Worker invocation did not carry kernel authorization context: %+v", invocation.Authorization)
	}
}

func TestWorkerPackageReconciliationWaitsForStartingAndUsesKernelStopDecision(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(PocketInput{ID: "abababab-abab-4aba-8aba-ababababac01", Items: []PocketItemInput{{
		ID: "worker", Kind: PocketItemWorker, Plugin: &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
		DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("Worker Load was not materialized")
	}
	driver := &Driver{Kind: DriverProcess, Package: "xallet.io/script-runner", PluginVersion: "0.1.0"}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)

	store.SetStatus(load.ID, StatusStarting, "starting Worker Package")
	supervisor.reconcileWorkerPackage(context.Background(), load, driver, mustGetState(t, store, load.ID))
	if len(worker.invocations) != 0 {
		t.Fatalf("in-flight Worker start was invoked a second time: %+v", worker.invocations)
	}

	store.SetDesiredStatus(load.ID, StatusStopped)
	supervisor.reconcileWorkerPackage(context.Background(), load, driver, mustGetState(t, store, load.ID))
	if len(worker.invocations) != 1 || worker.invocations[0].Operation != pluginprotocol.OperationRemove {
		t.Fatalf("Kernel stop decision did not invoke Worker removal once: %+v", worker.invocations)
	}
}

func mustGetState(t *testing.T, store *Store, loadID string) State {
	t.Helper()
	state, found := store.Get(loadID)
	if !found {
		t.Fatalf("missing Worker state %s", loadID)
	}
	return state
}

func TestWorkerPackageBlocksWhenDeclaredBuilderIsUnavailable(t *testing.T) {
	load := Manifest{
		ID: "missing-builder-load", ServiceID: "missing-builder-service", Name: "Missing Builder",
		Capabilities: []string{"runtime.missing-builder"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverProcess, Package: "xallet.io/script-runner", PluginVersion: "0.1.0",
		}}},
	}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{load}), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-missing-builder", DisplayName: "Missing Builder"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ControlPlane().PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatal(err)
	}

	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)
	state, err := supervisor.Start(context.Background(), load)
	if !errors.Is(err, ErrWorkerBuilderUnavailable) {
		t.Fatalf("expected Builder admission failure, got state=%+v err=%v", state, err)
	}
	if state.Status != StatusBlocked || len(worker.invocations) != 0 {
		t.Fatalf("Worker crossed the boundary without its Builder Package: state=%+v invocations=%d", state, len(worker.invocations))
	}
}

func TestWorkerPackageCarriesSelectedBuilderAcrossAdmission(t *testing.T) {
	const builderID = "package:builder/worker-test"
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{{
		ServiceID: "builder-worker", Capabilities: []string{"runtime.worker-builder-test"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverProcess, Package: "xallet.io/script-runner", PluginVersion: "0.1.0",
		}}},
	}}), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-builder-worker", DisplayName: "Builder Worker"}); err != nil {
		t.Fatal(err)
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "abababab-abab-4aba-8aba-abababababaf", Items: []PocketItemInput{{
		ID: "builder-worker", Kind: PocketItemWorker, Source: "builder-worker", Approval: "approval-builder-worker", DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("Builder Worker Load was not materialized")
	}
	identity, err := store.LocalIdentity()
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	inventory.Packages = append(inventory.Packages, HostRuntimePackage{
		Schema: "xallet.runtime.package.v1", ID: builderID, Name: "Python",
		Roles: []PackageRole{PackageRoleBuilder}, SourceKind: "toolchain", Version: "3.12.4",
		Capabilities: []string{"runtime.worker-builder-test"}, Ownership: "observed", Status: "available", ObservedAt: now,
	})
	inventory.NodeID = identity.NodeID
	inventory.ObservedAt = now
	inventory.Computer.Health.InventoryFresh = true
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatal(err)
	}

	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)
	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("start Worker with an available Builder: state=%+v err=%v", state, err)
	}
	if len(worker.invocations) != 1 {
		t.Fatalf("expected one Worker invocation, got %d", len(worker.invocations))
	}
	invocation := worker.invocations[0]
	if invocation.BuilderPackageID != builderID {
		t.Fatalf("Worker invocation did not carry selected Builder Package: %+v", invocation)
	}
	if invocation.Authorization == nil || invocation.Authorization.PackageID != "xallet.io/script-runner" || invocation.Authorization.BuilderPackageID != builderID {
		t.Fatalf("Worker authorization was not retained: %+v", invocation.Authorization)
	}
	state, found = store.Get(load.ID)
	if !found || state.BuilderPackageID != builderID {
		t.Fatalf("selected Builder was not persisted on Worker state: %+v", state)
	}
	// The local inventory projection is exercised with a process-backed state;
	// the selected Builder identity is independent of the private process data.
	store.SetProcessStarted(load.ID, 4242, "private-worker", []string{"python3"})
	_, workers, _ := observeLocalRuntimeWorkers(store, identity.NodeID, time.Now().UTC())
	workerID := store.WorkerIDForLoad(load.ID)
	var projected HostRuntimeWorker
	for _, value := range workers {
		if value.ID == workerID {
			projected = value
			break
		}
	}
	if projected.PackageID != "xallet.io/script-runner" || projected.BuilderPackageID != builderID {
		t.Fatalf("selected Builder was not projected on the live Worker: %+v", projected)
	}
}

func TestExplicitCompositionDoesNotInvokeRemovedWorkerPackage(t *testing.T) {
	load := Manifest{
		ID: "removed-worker-load", ServiceID: "worker-service", WorkerID: "worker:removed",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverProcess, Package: "xallet.io/script-runner", PluginVersion: "0.1.0",
		}}},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	if _, err := store.RegisterRuntimeManifest(load); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)
	supervisor.activePluginManifests = map[string]PluginManifest{}
	supervisor.SetCompositionConfigured(true)

	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Status != StatusFailed {
		t.Fatalf("removed Worker Package was invoked: state=%+v err=%v", state, err)
	}
	if len(worker.invocations) != 0 {
		t.Fatalf("removed Worker Package received %d invocation(s)", len(worker.invocations))
	}
}

func TestExecutableWorkerPackageRunsDirectlyOnComputer(t *testing.T) {
	workerBinary := executableWorkerPackageForTest(t, "xallet-package-script-runner")
	brokerBinary := executableWorkerPackageForTest(t, "xallet-package-host-broker")
	root := packageIPCWorkspaceForTest(t)
	command, args := directWorkerCommand()
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(PocketInput{
		ID: "abababab-abab-4aba-8aba-abababababba",
		Items: []PocketItemInput{{
			ID: "direct-worker", Kind: PocketItemWorker,
			Plugin:        &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
			Configuration: map[string]any{"command": command, "args": stringSliceAsAny(args)},
			Approval:      "approval-direct-worker", DesiredStatus: string(StatusRunning),
		}},
	})
	if err != nil {
		t.Fatalf("materialize executable Worker Pocket: %v", err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("executable Worker Load was not materialized")
	}

	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	workerManifest := PluginManifest{
		ID: "xallet.io/script-runner", Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceAction,
			pluginprotocol.SurfaceReconciliation, pluginprotocol.SurfaceEventSource,
		},
		Capabilities: []string{"apply", "observe", "update", "remove", "health"},
		Provides:     []string{"worker.local-script"}, Requires: []PackageRequirement{{
			PackageID: hostBrokerPackageID, Capability: "host.capability.enforce", Role: PackageRoleOrganizer,
		}}, Permissions: []string{"process"}, Executable: workerBinary, Transport: "ipc",
	}
	brokerManifest := PluginManifest{
		ID: hostBrokerPackageID, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction},
		Capabilities: []string{"apply", "health"},
		Provides:     []string{"host.capability.enforce", string(hostprotocol.CapabilityProcessSpawn)},
		Permissions:  []string{"process"}, Executable: brokerBinary, Transport: "ipc",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, []PluginManifest{workerManifest, brokerManifest}); err != nil {
		t.Fatalf("start executable Worker Package: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("stop executable Worker Package: %v", err)
		}
	})

	endpoint, err := packageIPCEndpoint(root, workerManifest.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(endpoint); err != nil {
		t.Fatalf("Worker Package IPC endpoint was not created: %v; lifecycle=%+v", err, supervisor.PluginLifecycleStates())
	}
	state, err := supervisor.Start(ctx, load)
	if err != nil {
		t.Fatalf("run Worker directly on Computer: %v", err)
	}
	if state.Status != StatusStopped || state.DesiredStatus != StatusStopped || state.Message != "Worker completed" {
		t.Fatalf("unexpected direct Worker state: %+v", state)
	}
	lifecycle, err := supervisor.CheckPluginHealth(ctx, workerManifest.ID)
	if err != nil || lifecycle.Status != PluginStatusReady || !lifecycle.Ready {
		t.Fatalf("Worker Package was not healthy after action: state=%+v err=%v", lifecycle, err)
	}

	shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutdownCancel()
	if err := supervisor.Shutdown(shutdownContext); err != nil {
		t.Fatalf("shutdown executable Worker Package: %v", err)
	}
	if _, err := os.Stat(endpoint); !os.IsNotExist(err) {
		t.Fatalf("Worker Package IPC endpoint survived shutdown: err=%v", err)
	}
}

func packageIPCWorkspaceForTest(t *testing.T) string {
	t.Helper()
	if goruntime.GOOS == "windows" {
		return t.TempDir()
	}
	root, err := os.MkdirTemp("/tmp", "xallet-worker-package-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	return root
}

func executableWorkerPackageForTest(t *testing.T, name string) string {
	t.Helper()
	configured := ""
	if name == "xallet-package-script-runner" {
		configured = os.Getenv("XALLET_SCRIPT_RUNNER_BINARY")
	}
	if configured != "" {
		if info, err := os.Stat(configured); err != nil || info.IsDir() {
			t.Fatalf("configured Worker Package binary %q is unavailable: %v", configured, err)
		}
		return configured
	}
	_, source, _, ok := goruntime.Caller(0)
	if !ok {
		t.Skip("cannot locate repository root for executable Worker Package test")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "../../.."))
	binary := filepath.Join(root, "backend", "bin", name)
	if goruntime.GOOS == "windows" {
		binary += ".exe"
	}
	if info, err := os.Stat(binary); err != nil || info.IsDir() {
		t.Skipf("build %s before running executable Worker Package acceptance test", binary)
	}
	return binary
}

func directWorkerCommand() (string, []string) {
	if goruntime.GOOS == "windows" {
		return "cmd.exe", []string{"/C", "echo worker-package-ok"}
	}
	return "printf", []string{"worker-package-ok"}
}

func stringSliceAsAny(values []string) []any {
	result := make([]any, len(values))
	for index, value := range values {
		result[index] = value
	}
	return result
}

func TestWorkerPackageBlocksActionWithoutApprovalBeforeInvocation(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(PocketInput{ID: "abababab-abab-4aba-8aba-abababababac", Items: []PocketItemInput{{
		ID: "script", Kind: PocketItemWorker,
		Plugin:        &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
		Configuration: map[string]any{"command": "node"}, DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatalf("materialize Worker Pocket: %v", err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("Worker Load was not materialized")
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)
	state, err := supervisor.Start(context.Background(), load)
	if err == nil || err.Error() != ErrWorkerAuthorizationRequired.Error() {
		t.Fatalf("expected missing approval to block Worker action, got %v", err)
	}
	if state.Status != StatusApprovalRequired || state.DesiredStatus != StatusRunning {
		t.Fatalf("missing approval should preserve desired state and expose approval status: %+v", state)
	}
	if len(worker.invocations) != 0 {
		t.Fatalf("unauthorized Worker was invoked: %+v", worker.invocations)
	}
}

func TestWorkerPackageSchedulesRetryAfterActionFailure(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(PocketInput{ID: "abababab-abab-4aba-8aba-abababababad", Items: []PocketItemInput{{
		ID: "script", Kind: PocketItemWorker,
		Plugin:        &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
		Configuration: map[string]any{"command": "node"}, Approval: "approval-1", DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatalf("materialize Worker Pocket: %v", err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("Worker Load was not materialized")
	}
	load.Restart = RestartPolicy{Mode: "on-failure", MaxAttempts: 2, BaseDelaySeconds: 1, MaxDelaySeconds: 2}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	supervisor.now = func() time.Time { return now }
	worker := &recordingWorkerPackage{errors: []error{errors.New("temporary Worker failure")}}
	supervisor.SetPlugin(worker)
	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Status != StatusFailed || state.DesiredStatus != StatusRunning || state.Reconcile.RestartAttempts != 1 || state.Reconcile.NextRestartAt == nil {
		t.Fatalf("expected Worker failure to schedule retry while preserving desired state: state=%+v err=%v", state, err)
	}
	now = state.Reconcile.NextRestartAt.Add(time.Millisecond)
	supervisor.ReconcileOnce(context.Background(), NewCatalog(nil))
	retried, _ := store.Get(load.ID)
	if len(worker.invocations) != 2 || retried.Status != StatusStopped || retried.DesiredStatus != StatusStopped || retried.Reconcile.RestartAttempts != 0 {
		t.Fatalf("expected scheduled Worker retry to converge after the transient failure: state=%+v invocations=%d", retried, len(worker.invocations))
	}
}

func TestWorkerPackageQuarantinesAfterRetryLimit(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	pocket, err := store.UpsertPocket(PocketInput{ID: "abababab-abab-4aba-8aba-abababababab", Items: []PocketItemInput{{
		ID: "script", Kind: PocketItemWorker,
		Plugin:        &PluginReference{Source: "xallet.io/script-runner", Version: "^0.1.0"},
		Configuration: map[string]any{"command": "node"}, Approval: "approval-1", DesiredStatus: string(StatusRunning),
	}}})
	if err != nil {
		t.Fatalf("materialize Worker Pocket: %v", err)
	}
	load, found := store.GetRuntimeManifest(pocket.Items[0].LoadIDs[0])
	if !found {
		t.Fatal("Worker Load was not materialized")
	}
	load.Restart = RestartPolicy{Mode: "on-failure", MaxAttempts: 1, BaseDelaySeconds: 1, MaxDelaySeconds: 1}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	supervisor.now = func() time.Time { return now }
	worker := &recordingWorkerPackage{errors: []error{errors.New("permanent Worker failure")}}
	supervisor.SetPlugin(worker)
	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Reconcile.RestartAttempts != 1 || state.Reconcile.Quarantined {
		t.Fatalf("expected first Worker failure to schedule one retry: state=%+v err=%v", state, err)
	}
	now = state.Reconcile.NextRestartAt.Add(time.Millisecond)
	driver, err := supervisor.driverFor(load)
	if err != nil {
		t.Fatalf("resolve Worker driver for retry: %v", err)
	}
	supervisor.reconcileWorkerPackage(context.Background(), load, driver, state)
	quarantined, _ := store.Get(load.ID)
	if !quarantined.Reconcile.Quarantined || quarantined.DesiredStatus != StatusRunning || len(worker.invocations) != 1 {
		t.Fatalf("expected Worker to quarantine after retry limit: state=%+v invocations=%d", quarantined, len(worker.invocations))
	}
	if quarantined.Reconcile.QuarantineReason == "" {
		t.Fatal("quarantine reason is required")
	}
}
