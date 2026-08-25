package runtime

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeProcessManager struct {
	mu        sync.Mutex
	nextPID   int
	starts    []ManagedProcessSpec
	processes map[int]*fakeManagedProcess
}

func newFakeProcessManager() *fakeProcessManager {
	return &fakeProcessManager{nextPID: 4000, processes: map[int]*fakeManagedProcess{}}
}

func (m *fakeProcessManager) Start(spec ManagedProcessSpec) (ManagedProcess, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextPID++
	process := &fakeManagedProcess{pid: m.nextPID, alive: true, waited: make(chan error, 1)}
	m.starts = append(m.starts, spec)
	m.processes[process.pid] = process
	return process, nil
}

func (m *fakeProcessManager) Find(pid int, identity string) (ManagedProcess, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	process, ok := m.processes[pid]
	if !ok {
		return nil, errors.New("process not found")
	}
	if process.Identity() != identity {
		return nil, errors.New("process identity mismatch")
	}
	return process, nil
}

type fakeManagedProcess struct {
	mu        sync.Mutex
	pid       int
	alive     bool
	stopCalls int
	waited    chan error
	once      sync.Once
}

func (p *fakeManagedProcess) PID() int {
	return p.pid
}

func (p *fakeManagedProcess) Identity() string {
	return "fake-process"
}

func (p *fakeManagedProcess) Alive() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.alive
}

func (p *fakeManagedProcess) Wait() error {
	return <-p.waited
}

func (p *fakeManagedProcess) Stop(context.Context, time.Duration) error {
	p.mu.Lock()
	p.stopCalls++
	p.mu.Unlock()
	p.complete(errors.New("terminated"))
	return nil
}

func (p *fakeManagedProcess) complete(err error) {
	p.once.Do(func() {
		p.mu.Lock()
		p.alive = false
		p.mu.Unlock()
		p.waited <- err
	})
}

func TestSupervisorManagesLongRunningProcessLifecycle(t *testing.T) {
	load := managedProcessTestLoad()
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeProcessManager()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(manager)

	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("start managed process: %v", err)
	}
	if state.Status != StatusRunning || state.Process == nil || state.Process.PID == 0 {
		t.Fatalf("expected running process state, got %+v", state)
	}
	if state.DesiredStatus != StatusRunning {
		t.Fatalf("expected running desired state, got %+v", state)
	}
	if len(manager.starts) != 1 {
		t.Fatalf("expected one process start, got %d", len(manager.starts))
	}
	spec := manager.starts[0]
	if spec.Command != "example-server" || len(spec.Args) != 1 || spec.Args[0] != "--serve" {
		t.Fatalf("unexpected process command: %s %v", spec.Command, spec.Args)
	}
	if spec.Environment["EXAMPLE_MODE"] != "managed" {
		t.Fatalf("expected manifest environment override, got %v", spec.Environment)
	}
	_, _ = io.WriteString(spec.Stdout, "ready\n")

	state, err = supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("repeat start managed process: %v", err)
	}
	if state.Status != StatusRunning || len(manager.starts) != 1 {
		t.Fatalf("repeat start created a duplicate process: state=%+v starts=%d", state, len(manager.starts))
	}

	state, err = supervisor.Stop(context.Background(), load)
	if err != nil {
		t.Fatalf("stop managed process: %v", err)
	}
	if state.Status != StatusStopped {
		t.Fatalf("expected stopped state, got %+v", state)
	}
	if state.DesiredStatus != StatusStopped {
		t.Fatalf("expected stopped desired state, got %+v", state)
	}
	process := manager.processes[state.Process.PID]
	if process.stopCalls != 1 || process.Alive() {
		t.Fatalf("expected one real stop call, got calls=%d alive=%v", process.stopCalls, process.Alive())
	}
}

func TestExplicitCompositionDisablesDirectLongRunningProcessFallback(t *testing.T) {
	load := managedProcessTestLoad()
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	manager := newFakeProcessManager()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(manager)
	supervisor.SetProcessPackageFallback(false)

	state, err := supervisor.Start(context.Background(), load)
	if err == nil || state.Status != StatusUnsupported {
		t.Fatalf("expected direct process fallback to be unavailable, state=%+v err=%v", state, err)
	}
	if len(manager.starts) != 0 {
		t.Fatalf("direct process manager started despite explicit composition: %d", len(manager.starts))
	}
}

func TestSupervisorMarksUnexpectedProcessExitFailed(t *testing.T) {
	load := managedProcessTestLoad()
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeProcessManager()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetProcessManager(manager)

	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("start managed process: %v", err)
	}
	manager.processes[state.Process.PID].complete(errors.New("exit status 7"))

	waitForLoadStatus(t, store, load.ID, StatusFailed)
	failed, _ := store.Get(load.ID)
	if failed.Process == nil || failed.Process.ExitedAt == nil {
		t.Fatalf("expected persisted exit metadata, got %+v", failed)
	}
}

func TestSupervisorReconcilesPersistedManagedProcess(t *testing.T) {
	load := managedProcessTestLoad()
	catalog := NewCatalog([]Manifest{load})
	statePath := filepath.Join(t.TempDir(), "state.json")
	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	store.SetProcessStarted(load.ID, 4101, "fake-process", []string{"example-server", "--serve"})
	if err := store.ControlPlane().Close(); err != nil {
		t.Fatalf("close first control plane: %v", err)
	}

	restored, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	defer restored.ControlPlane().Close()
	manager := newFakeProcessManager()
	manager.processes[4101] = &fakeManagedProcess{pid: 4101, alive: true, waited: make(chan error, 1)}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, restored, &fakeRunner{})
	supervisor.SetProcessManager(manager)
	supervisor.ReconcileProcesses()

	state, _ := restored.Get(load.ID)
	if state.Status != StatusRunning || state.Process == nil || state.Process.PID != 4101 {
		t.Fatalf("expected reconciled running process, got %+v", state)
	}
}

func managedProcessTestLoad() Manifest {
	return Manifest{
		ID:        "11111111-1111-4111-8111-111111111111",
		ServiceID: "managed-test",
		Name:      "Managed Test",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:        DriverProcess,
					Command:     "example-server",
					Args:        []string{"--serve"},
					Action:      "start",
					Environment: map[string]string{"EXAMPLE_MODE": "managed"},
				},
			},
		},
	}
}

func waitForLoadStatus(t *testing.T, store *Store, loadID string, expected LoadStatus) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		state, _ := store.Get(loadID)
		if state.Status == expected {
			return
		}
		time.Sleep(time.Millisecond)
	}
	state, _ := store.Get(loadID)
	t.Fatalf("timed out waiting for %s, got %+v", expected, state)
}
