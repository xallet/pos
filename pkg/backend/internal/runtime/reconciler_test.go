package runtime

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestBoundedManifestJobsLimitsConcurrentRuntimeWork(t *testing.T) {
	loads := make([]Manifest, 16)
	var active atomic.Int32
	var maximum atomic.Int32
	var completed atomic.Int32
	runBoundedManifestJobs(context.Background(), loads, 4, func(_ context.Context, _ Manifest) {
		current := active.Add(1)
		for {
			previous := maximum.Load()
			if current <= previous || maximum.CompareAndSwap(previous, current) {
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
		active.Add(-1)
		completed.Add(1)
	})
	if maximum.Load() != 4 {
		t.Fatalf("expected bounded concurrency of 4, observed %d", maximum.Load())
	}
	if completed.Load() != int32(len(loads)) {
		t.Fatalf("expected all manifest jobs to complete, got %d/%d", completed.Load(), len(loads))
	}
}

type fakeHealthProber struct {
	mu      sync.Mutex
	results []HealthProbeResult
	calls   int
}

func (p *fakeHealthProber) Probe(context.Context, string, Manifest, *Driver) HealthProbeResult {
	p.mu.Lock()
	defer p.mu.Unlock()
	index := p.calls
	p.calls++
	if index >= len(p.results) {
		index = len(p.results) - 1
	}
	return p.results[index]
}

func TestReconcilerMarksHealthyManagedProcessRunning(t *testing.T) {
	load := managedProcessTestLoad()
	load.Health = &HealthCheck{URL: "http://localhost/health"}
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeProcessManager()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(manager)
	supervisor.SetHealthProber(&fakeHealthProber{results: []HealthProbeResult{
		{Configured: true, Healthy: true, Message: "ready"},
	}})

	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("start managed process: %v", err)
	}
	if state.Status != StatusStarting || state.Health.Status != HealthStarting {
		t.Fatalf("expected readiness wait after start, got %+v", state)
	}

	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(load.ID)
	if state.Status != StatusRunning || state.Health.Status != HealthHealthy {
		t.Fatalf("expected healthy running state, got %+v", state)
	}
}

func TestReconcilerRestartsAfterHealthFailureThreshold(t *testing.T) {
	load := managedProcessTestLoad()
	load.Health = &HealthCheck{URL: "http://localhost/health"}
	load.Restart = RestartPolicy{
		Mode:               "on-failure",
		MaxAttempts:        3,
		BaseDelaySeconds:   1,
		MaxDelaySeconds:    4,
		UnhealthyThreshold: 2,
	}
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeProcessManager()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(manager)
	now := time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)
	supervisor.now = func() time.Time { return now }
	supervisor.SetHealthProber(&fakeHealthProber{results: []HealthProbeResult{
		{Configured: true, Healthy: false, Message: "not ready"},
		{Configured: true, Healthy: false, Message: "not ready"},
		{Configured: true, Healthy: true, Message: "ready"},
	}})

	if _, err := supervisor.Start(context.Background(), load); err != nil {
		t.Fatalf("start managed process: %v", err)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ := store.Get(load.ID)
	if state.Health.ConsecutiveFailures != 1 || state.Status != StatusStarting {
		t.Fatalf("expected first health failure to remain starting, got %+v", state)
	}

	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(load.ID)
	if state.Status != StatusFailed || state.Reconcile.RestartAttempts != 1 || state.Reconcile.NextRestartAt == nil {
		t.Fatalf("expected scheduled restart after health threshold, got %+v", state)
	}
	if len(manager.starts) != 1 {
		t.Fatalf("expected no immediate restart, got %d starts", len(manager.starts))
	}

	now = state.Reconcile.NextRestartAt.Add(time.Millisecond)
	supervisor.ReconcileOnce(context.Background(), catalog)
	if len(manager.starts) != 2 {
		t.Fatalf("expected managed process restart after backoff, got %d starts", len(manager.starts))
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(load.ID)
	if state.Status != StatusRunning || state.Health.Status != HealthHealthy || state.Reconcile.RestartAttempts != 0 {
		t.Fatalf("expected healthy restart with reset backoff, got %+v", state)
	}
}

func TestReconcilerDoesNotRestartWhenRecoveryPolicyIsNever(t *testing.T) {
	load := managedProcessTestLoad()
	load.Health = &HealthCheck{URL: "http://localhost/health"}
	load.Restart = RestartPolicy{
		Mode:               "never",
		UnhealthyThreshold: 1,
	}
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeProcessManager()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(manager)
	supervisor.SetHealthProber(&fakeHealthProber{results: []HealthProbeResult{
		{Configured: true, Healthy: false, Message: "not ready"},
	}})

	if _, err := supervisor.Start(context.Background(), load); err != nil {
		t.Fatalf("start managed process: %v", err)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ := store.Get(load.ID)
	if state.Status != StatusFailed || state.Reconcile.RestartAttempts != 0 || state.Reconcile.NextRestartAt != nil {
		t.Fatalf("expected never policy to fail without scheduling recovery, got %+v", state)
	}
	if len(manager.starts) != 1 {
		t.Fatalf("expected only the requested start, got %d starts", len(manager.starts))
	}
}

func TestReconcilerRestartsMissingManagedOCILoad(t *testing.T) {
	load := Manifest{
		ID:   "oci-test",
		Name: "OCI Test",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:  DriverOCI,
					Image: "ghcr.io/example/api:1",
					Engine: EnginePlacement{
						Pin: EngineDocker,
					},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	store.SetDesiredStatus(load.ID, StatusRunning)
	store.SetStatus(load.ID, StatusFailed, "service disappeared")
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	operations := &[]string{}
	mu := &sync.Mutex{}
	containers := NewContainerEngineRegistry(&fakeContainerEngine{
		id:  EngineDocker,
		mu:  mu,
		ops: operations,
	})
	supervisor.SetOCIRuntime(NewEngineRegistry(staticEngineProbe{inventory: EngineInventory{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci"},
	}}), containers)
	supervisor.SetHealthProber(&fakeHealthProber{results: []HealthProbeResult{
		{Configured: false, Healthy: true, Message: "no health probe configured"},
	}})

	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ := store.Get(load.ID)
	if state.Status != StatusStarting {
		t.Fatalf("expected missing managed OCI load to restart, state=%+v operations=%v", state, *operations)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(load.ID)
	if state.Status != StatusRunning || state.Health.Status != HealthNotConfigured {
		t.Fatalf("expected observed managed OCI load running, got %+v", state)
	}
}

func TestReconcilerBlocksManagedOCILoadWhenRuntimeIsDegraded(t *testing.T) {
	load := Manifest{
		ID:   "oci-degraded-runtime-test",
		Name: "OCI Degraded Runtime Test",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {Enabled: true, Driver: &Driver{
				Kind: DriverOCI, Image: "ghcr.io/example/api:1", Engine: EnginePlacement{Pin: EngineDocker},
			}},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	store.SetDesiredStatus(load.ID, StatusRunning)
	operations := &[]string{}
	mu := &sync.Mutex{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: EngineInventory{EngineID: EngineDocker, Available: true, Health: "degraded", Capabilities: []string{"image.oci"}}}),
		NewContainerEngineRegistry(&fakeContainerEngine{id: EngineDocker, mu: mu, ops: operations}),
	)

	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ := store.Get(load.ID)
	if state.Status != StatusBlocked || state.Reconcile.RestartAttempts != 0 {
		t.Fatalf("expected degraded runtime to block without restart loop, state=%+v", state)
	}
	if len(*operations) != 0 {
		t.Fatalf("expected no container operations while runtime is degraded, got %v", *operations)
	}
	supervisor.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: EngineInventory{EngineID: EngineDocker, Available: true, Health: "healthy", Capabilities: []string{"image.oci"}}}),
		NewContainerEngineRegistry(&fakeContainerEngine{id: EngineDocker, mu: mu, ops: operations}),
	)
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(load.ID)
	if state.Status != StatusStarting {
		t.Fatalf("expected healthy runtime observation to resume start, state=%+v", state)
	}
}

func TestDesiredStateWakesManagedOCIReconciler(t *testing.T) {
	load := Manifest{
		ID:   "desired-oci-test",
		Name: "Desired OCI Test",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:  DriverOCI,
					Image: "ghcr.io/example/api:1",
					Engine: EnginePlacement{
						Pin: EngineDocker,
					},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	operations := &[]string{}
	mu := &sync.Mutex{}
	supervisor.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: EngineInventory{
			EngineID:     EngineDocker,
			Available:    true,
			Health:       "healthy",
			Capabilities: []string{"image.oci"},
		}}),
		NewContainerEngineRegistry(&fakeContainerEngine{
			id:  EngineDocker,
			mu:  mu,
			ops: operations,
		}),
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	supervisor.StartReconciler(ctx, catalog, time.Hour)
	if _, err := supervisor.SetDesired(load, StatusRunning); err != nil {
		t.Fatalf("set desired state: %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		state, _ := store.Get(load.ID)
		if state.Status == StatusRunning {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	state, _ := store.Get(load.ID)
	t.Fatalf("expected wake-driven OCI convergence, got %+v operations=%v", state, *operations)
}

func TestReconcilerConvergesStandaloneApplicationDesiredState(t *testing.T) {
	catalog := NewCatalog(nil)
	store := NewStore(HostDesktop, catalog)
	spec := PocketSpec{
		Name: "standalone-app",
		Items: map[string]PocketItem{
			"api": {
				Image: "example/api:1",
				Extension: PocketItemExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	inventory := EngineInventory{
		EngineID:     EngineDocker,
		Available:    true,
		Health:       "healthy",
		Capabilities: []string{"image.oci"},
	}
	plan, err := (PocketPlanner{}).Plan(spec, []EngineInventory{inventory})
	if err != nil {
		t.Fatalf("plan application: %v", err)
	}
	if _, err := store.SavePocket(spec, plan); err != nil {
		t.Fatalf("save application: %v", err)
	}
	if _, err := store.SetPocketDesired(spec.Name, PocketRunning); err != nil {
		t.Fatalf("set application desired state: %v", err)
	}
	operations := &[]string{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: inventory}),
		NewContainerEngineRegistry(&fakeContainerEngine{
			id:  EngineDocker,
			mu:  &sync.Mutex{},
			ops: operations,
		}),
	)

	supervisor.ReconcileOnce(context.Background(), catalog)
	record, err := store.GetPocketRuntime(spec.Name)
	if err != nil {
		t.Fatalf("get application: %v", err)
	}
	if record.Status != PocketRunning || len(record.Loads) != 1 {
		t.Fatalf("expected standalone application convergence, got %+v operations=%v", record, *operations)
	}
	pocketID := record.Plan.Pockets[0].PocketID
	view, ok := store.GetPocketView(pocketID)
	if !ok || len(view.Items) != 1 || len(view.Loads) != 1 || view.Loads[0].ApplicationID != spec.Name || view.Loads[0].ItemID != "api" {
		t.Fatalf("expected reconciled application to expose canonical Item/Load view, got %+v", view)
	}
	if _, err := uuid.Parse(view.Loads[0].LoadID); err != nil {
		t.Fatalf("expected application Load UUID, got %q: %v", view.Loads[0].LoadID, err)
	}
}
