package runtime

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var ErrUnsupportedDriver = errors.New("unsupported workload driver")

type Runner interface {
	Run(ctx context.Context, dir string, environment map[string]string, name string, args ...string) ([]byte, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir string, environment map[string]string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = mergedEnvironment(environment)
	return cmd.CombinedOutput()
}

type Supervisor struct {
	root           string
	host           HostKind
	store          *Store
	runner         Runner
	processManager ProcessManager
	processMu      sync.Mutex
	processes      map[string]ManagedProcess
}

func NewSupervisor(root string, host HostKind, store *Store, runner Runner) *Supervisor {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &Supervisor{
		root:           root,
		host:           host,
		store:          store,
		runner:         runner,
		processManager: ExecProcessManager{},
		processes:      map[string]ManagedProcess{},
	}
}

func (s *Supervisor) SetProcessManager(manager ProcessManager) {
	if manager == nil {
		manager = ExecProcessManager{}
	}
	s.processMu.Lock()
	s.processManager = manager
	s.processMu.Unlock()
}

func (s *Supervisor) Start(ctx context.Context, workload Manifest) (State, error) {
	driver, err := s.driverFor(workload)
	if err != nil {
		return s.store.SetStatus(workload.ID, StatusUnsupported, err.Error()), err
	}
	if driver.Kind == DriverProcess && managesLongRunningProcess(driver) {
		return s.startManagedProcess(workload.ID, driver)
	}

	s.store.SetStatus(workload.ID, StatusStarting, "starting workload")
	out, err := s.runDriver(ctx, driver, "start")
	if len(out) > 0 {
		s.store.AppendLog(workload.ID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(workload.ID, "start failed: %v", err)
		return s.store.SetStatus(workload.ID, StatusFailed, err.Error()), err
	}
	return s.store.SetStatus(workload.ID, StatusRunning, "workload running"), nil
}

func (s *Supervisor) Stop(ctx context.Context, workload Manifest) (State, error) {
	driver, err := s.driverFor(workload)
	if err != nil {
		return s.store.SetStatus(workload.ID, StatusUnsupported, err.Error()), err
	}
	if driver.Kind == DriverProcess && managesLongRunningProcess(driver) {
		return s.stopManagedProcess(ctx, workload.ID, driver)
	}
	if driver.Kind == DriverProcess {
		return s.store.SetStatus(workload.ID, StatusStopped, "one-shot process is not running"), nil
	}

	s.store.SetStatus(workload.ID, StatusStopping, "stopping workload")
	out, err := s.runDriver(ctx, driver, "stop")
	if len(out) > 0 {
		s.store.AppendLog(workload.ID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(workload.ID, "stop failed: %v", err)
		return s.store.SetStatus(workload.ID, StatusFailed, err.Error()), err
	}
	return s.store.SetStatus(workload.ID, StatusStopped, "workload stopped"), nil
}

func (s *Supervisor) Restart(ctx context.Context, workload Manifest) (State, error) {
	if _, err := s.Stop(ctx, workload); err != nil {
		state, _ := s.store.Get(workload.ID)
		return state, err
	}
	return s.Start(ctx, workload)
}

func (s *Supervisor) ReconcileProcesses() {
	for _, state := range s.store.List() {
		if state.Process == nil {
			continue
		}
		switch state.Status {
		case StatusStarting, StatusRunning, StatusStopping:
		default:
			continue
		}
		process, err := s.processManager.Find(state.Process.PID, state.Process.Identity)
		if err != nil || !process.Alive() {
			message := "managed process was not running when xalletd started"
			if err != nil {
				message += ": " + err.Error()
			}
			s.store.SetProcessExited(state.WorkloadID, StatusFailed, message, nil)
			continue
		}
		s.processMu.Lock()
		s.processes[state.WorkloadID] = process
		s.processMu.Unlock()
		s.store.SetStatus(state.WorkloadID, StatusRunning, "managed process recovered after xalletd restart")
	}
}

func (s *Supervisor) driverFor(workload Manifest) (*Driver, error) {
	target, ok := workload.Hosts[s.host]
	if !ok || !target.Enabled || target.Driver == nil {
		return nil, fmt.Errorf("%w: %s cannot run on %s", ErrUnsupportedDriver, workload.ID, s.host)
	}
	return target.Driver, nil
}

func (s *Supervisor) runDriver(ctx context.Context, driver *Driver, action string) (string, error) {
	switch driver.Kind {
	case DriverCompose:
		return s.runCompose(ctx, driver, action)
	case DriverProcess:
		return s.runProcess(ctx, driver, action)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedDriver, driver.Kind)
	}
}

func (s *Supervisor) runCompose(ctx context.Context, driver *Driver, action string) (string, error) {
	args := []string{"compose"}
	for _, profile := range driver.Profiles {
		args = append(args, "--profile", profile)
	}
	if driver.ComposeFile != "" {
		args = append(args, "-f", driver.ComposeFile)
	}
	switch action {
	case "start":
		args = append(args, "up", "-d")
	case "stop":
		args = append(args, "stop")
	default:
		return "", fmt.Errorf("unknown compose action: %s", action)
	}
	args = append(args, driver.Services...)

	out, err := s.runner.Run(ctx, s.root, nil, "docker", args...)
	return string(out), err
}

func (s *Supervisor) runProcess(ctx context.Context, driver *Driver, action string) (string, error) {
	if action == "stop" {
		return "", errors.New("one-shot processes do not support stop")
	}
	if driver.Command == "" {
		return "", errors.New("process driver command is required")
	}
	dir := s.root
	if driver.CWD != "" {
		dir = filepath.Join(s.root, driver.CWD)
	}
	out, err := s.runner.Run(ctx, dir, driver.Environment, driver.Command, driver.Args...)
	return string(out), err
}

func managesLongRunningProcess(driver *Driver) bool {
	return driver.Detached || driver.Action == "start"
}

func (s *Supervisor) startManagedProcess(workloadID string, driver *Driver) (State, error) {
	if strings.TrimSpace(driver.Command) == "" {
		err := errors.New("process driver command is required")
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}

	if process := s.lookupManagedProcess(workloadID); process != nil && process.Alive() {
		return s.store.SetStatus(workloadID, StatusRunning, "managed process already running"), nil
	}

	s.store.SetStatus(workloadID, StatusStarting, "starting managed process")
	stdout := newProcessLogWriter(s.store, workloadID, "stdout")
	stderr := newProcessLogWriter(s.store, workloadID, "stderr")
	directory := s.root
	if driver.CWD != "" {
		directory = filepath.Join(s.root, driver.CWD)
	}
	process, err := s.processManager.Start(ManagedProcessSpec{
		Directory:   directory,
		Command:     driver.Command,
		Args:        append([]string(nil), driver.Args...),
		Environment: cloneStringMap(driver.Environment),
		Stdout:      stdout,
		Stderr:      stderr,
	})
	if err != nil {
		s.store.AppendLog(workloadID, "start failed: %v", err)
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}

	s.processMu.Lock()
	s.processes[workloadID] = process
	s.processMu.Unlock()
	command := append([]string{driver.Command}, driver.Args...)
	state := s.store.SetProcessStarted(workloadID, process.PID(), process.Identity(), command)
	s.store.AppendLog(workloadID, "managed process started with pid %d", process.PID())
	go s.monitorManagedProcess(workloadID, process, stdout, stderr)
	return state, nil
}

func (s *Supervisor) stopManagedProcess(ctx context.Context, workloadID string, driver *Driver) (State, error) {
	process := s.lookupManagedProcess(workloadID)
	if process == nil || !process.Alive() {
		return s.store.SetProcessExited(workloadID, StatusStopped, "managed process is not running", nil), nil
	}

	s.store.SetStatus(workloadID, StatusStopping, "stopping managed process")
	timeout := 10 * time.Second
	if driver.TimeoutSeconds > 0 {
		timeout = time.Duration(driver.TimeoutSeconds) * time.Second
	}
	if err := process.Stop(ctx, timeout); err != nil {
		s.store.AppendLog(workloadID, "stop failed: %v", err)
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}
	s.removeManagedProcess(workloadID, process)
	s.store.AppendLog(workloadID, "managed process stopped")
	return s.store.SetProcessExited(workloadID, StatusStopped, "managed process stopped", nil), nil
}

func (s *Supervisor) lookupManagedProcess(workloadID string) ManagedProcess {
	s.processMu.Lock()
	process := s.processes[workloadID]
	s.processMu.Unlock()
	if process != nil {
		return process
	}
	state, ok := s.store.Get(workloadID)
	if !ok || state.Process == nil || state.Process.PID <= 0 {
		return nil
	}
	process, err := s.processManager.Find(state.Process.PID, state.Process.Identity)
	if err != nil {
		return nil
	}
	s.processMu.Lock()
	s.processes[workloadID] = process
	s.processMu.Unlock()
	return process
}

func (s *Supervisor) monitorManagedProcess(
	workloadID string,
	process ManagedProcess,
	stdout, stderr *processLogWriter,
) {
	err := process.Wait()
	stdout.Flush()
	stderr.Flush()
	s.removeManagedProcess(workloadID, process)
	exitCode := managedProcessExitCode(err)
	state, _ := s.store.Get(workloadID)
	if state.Status == StatusStopping || state.Status == StatusStopped {
		s.store.SetProcessExited(workloadID, StatusStopped, "managed process stopped", exitCode)
		return
	}
	if err != nil {
		s.store.AppendLog(workloadID, "managed process exited: %v", err)
		s.store.SetProcessExited(workloadID, StatusFailed, "managed process exited unexpectedly", exitCode)
		return
	}
	s.store.AppendLog(workloadID, "managed process exited")
	s.store.SetProcessExited(workloadID, StatusStopped, "managed process exited", exitCode)
}

func (s *Supervisor) removeManagedProcess(workloadID string, process ManagedProcess) {
	s.processMu.Lock()
	if current := s.processes[workloadID]; current == process {
		delete(s.processes, workloadID)
	}
	s.processMu.Unlock()
}
