package runtime

import (
	"context"
	"sync"
	"testing"
	"time"
)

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
	workload := managedProcessTestWorkload()
	workload.Health = &HealthCheck{URL: "http://localhost/health"}
	catalog := NewCatalog([]Manifest{workload})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeProcessManager()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(manager)
	supervisor.SetHealthProber(&fakeHealthProber{results: []HealthProbeResult{
		{Configured: true, Healthy: true, Message: "ready"},
	}})

	state, err := supervisor.Start(context.Background(), workload)
	if err != nil {
		t.Fatalf("start managed process: %v", err)
	}
	if state.Status != StatusStarting || state.Health.Status != HealthStarting {
		t.Fatalf("expected readiness wait after start, got %+v", state)
	}

	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(workload.ID)
	if state.Status != StatusRunning || state.Health.Status != HealthHealthy {
		t.Fatalf("expected healthy running state, got %+v", state)
	}
}

func TestReconcilerRestartsAfterHealthFailureThreshold(t *testing.T) {
	workload := managedProcessTestWorkload()
	workload.Health = &HealthCheck{URL: "http://localhost/health"}
	workload.Restart = RestartPolicy{
		Mode:               "on-failure",
		MaxAttempts:        3,
		BaseDelaySeconds:   1,
		MaxDelaySeconds:    4,
		UnhealthyThreshold: 2,
	}
	catalog := NewCatalog([]Manifest{workload})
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

	if _, err := supervisor.Start(context.Background(), workload); err != nil {
		t.Fatalf("start managed process: %v", err)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ := store.Get(workload.ID)
	if state.Health.ConsecutiveFailures != 1 || state.Status != StatusStarting {
		t.Fatalf("expected first health failure to remain starting, got %+v", state)
	}

	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(workload.ID)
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
	state, _ = store.Get(workload.ID)
	if state.Status != StatusRunning || state.Health.Status != HealthHealthy || state.Reconcile.RestartAttempts != 0 {
		t.Fatalf("expected healthy restart with reset backoff, got %+v", state)
	}
}

func TestReconcilerRestartsMissingManagedOCIWorkload(t *testing.T) {
	workload := Manifest{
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
	catalog := NewCatalog([]Manifest{workload})
	store := NewStore(HostDesktop, catalog)
	store.SetDesiredStatus(workload.ID, StatusRunning)
	store.SetStatus(workload.ID, StatusFailed, "service disappeared")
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
		Capabilities: []string{"image.oci"},
	}}), containers)
	supervisor.SetHealthProber(&fakeHealthProber{results: []HealthProbeResult{
		{Configured: false, Healthy: true, Message: "no health probe configured"},
	}})

	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ := store.Get(workload.ID)
	if state.Status != StatusStarting {
		t.Fatalf("expected missing managed OCI workload to restart, state=%+v operations=%v", state, *operations)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(workload.ID)
	if state.Status != StatusRunning || state.Health.Status != HealthNotConfigured {
		t.Fatalf("expected observed managed OCI workload running, got %+v", state)
	}
}

func TestDesiredStateWakesManagedOCIReconciler(t *testing.T) {
	workload := Manifest{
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
	catalog := NewCatalog([]Manifest{workload})
	store := NewStore(HostDesktop, catalog)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	operations := &[]string{}
	mu := &sync.Mutex{}
	supervisor.SetOCIRuntime(
		NewEngineRegistry(staticEngineProbe{inventory: EngineInventory{
			EngineID:     EngineDocker,
			Available:    true,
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
	if _, err := supervisor.SetDesired(workload, StatusRunning); err != nil {
		t.Fatalf("set desired state: %v", err)
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		state, _ := store.Get(workload.ID)
		if state.Status == StatusRunning {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	state, _ := store.Get(workload.ID)
	t.Fatalf("expected wake-driven OCI convergence, got %+v operations=%v", state, *operations)
}

func TestReconcilerConvergesStandaloneApplicationDesiredState(t *testing.T) {
	catalog := NewCatalog(nil)
	store := NewStore(HostDesktop, catalog)
	spec := ApplicationSpec{
		Name: "standalone-app",
		Services: map[string]ApplicationService{
			"api": {
				Image: "example/api:1",
				Extension: ApplicationServiceExtension{
					Engine: EnginePlacement{Pin: EngineDocker},
				},
			},
		},
	}
	inventory := EngineInventory{
		EngineID:     EngineDocker,
		Available:    true,
		Capabilities: []string{"image.oci"},
	}
	plan, err := (ApplicationPlanner{}).Plan(spec, []EngineInventory{inventory})
	if err != nil {
		t.Fatalf("plan application: %v", err)
	}
	if _, err := store.SaveApplication(spec, plan); err != nil {
		t.Fatalf("save application: %v", err)
	}
	if _, err := store.SetApplicationDesired(spec.Name, ApplicationRunning); err != nil {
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
	record, err := store.GetApplication(spec.Name)
	if err != nil {
		t.Fatalf("get application: %v", err)
	}
	if record.Status != ApplicationRunning || len(record.Instances) != 1 {
		t.Fatalf("expected standalone application convergence, got %+v operations=%v", record, *operations)
	}
}
