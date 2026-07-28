package runtime

import (
	"context"
	"strings"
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

type composeRunner struct {
	mu      sync.Mutex
	running bool
	calls   []string
}

func (r *composeRunner) Run(
	ctx context.Context,
	dir string,
	environment map[string]string,
	name string,
	args ...string,
) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	call := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, call)
	if strings.Contains(call, " ps --status running --services") {
		if r.running {
			return []byte("api\n"), nil
		}
		return nil, nil
	}
	if strings.Contains(call, " up -d") {
		r.running = true
	}
	if strings.Contains(call, " stop") {
		r.running = false
	}
	return []byte("ok"), nil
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

func TestReconcilerRestartsMissingComposeServices(t *testing.T) {
	runner := &composeRunner{}
	workload := Manifest{
		ID:   "compose-test",
		Name: "Compose Test",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:        DriverCompose,
					ComposeFile: "docker-compose.yml",
					Services:    []string{"api"},
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{workload})
	store := NewStore(HostDesktop, catalog)
	store.SetDesiredStatus(workload.ID, StatusRunning)
	store.SetStatus(workload.ID, StatusFailed, "service disappeared")
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, runner)
	supervisor.SetHealthProber(&fakeHealthProber{results: []HealthProbeResult{
		{Configured: false, Healthy: true, Message: "no health probe configured"},
	}})

	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ := store.Get(workload.ID)
	if !runner.running || state.Status != StatusStarting {
		t.Fatalf("expected missing Compose service to restart, running=%v state=%+v calls=%v", runner.running, state, runner.calls)
	}
	supervisor.ReconcileOnce(context.Background(), catalog)
	state, _ = store.Get(workload.ID)
	if state.Status != StatusRunning || state.Health.Status != HealthNotConfigured {
		t.Fatalf("expected observed Compose service running, got %+v", state)
	}
}
