package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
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
	root                  string
	host                  HostKind
	store                 *Store
	runner                Runner
	processManager        ProcessManager
	healthProber          HealthProber
	engines               *EngineRegistry
	containerEngines      *ContainerEngineRegistry
	applicationController *ApplicationController
	endpointAdvertiseHost string
	planner               ApplicationPlanner
	processMu             sync.Mutex
	reconcileMu           sync.Mutex
	reconcileWake         chan struct{}
	vmMu                  sync.Mutex
	driveMountMu          sync.Mutex
	processes             map[string]ManagedProcess
	virtualMachines       map[string]VirtualMachine
	driveMounts           map[string]ManagedProcess
	vmManagers            map[VMHypervisor]VirtualMachineManager
	now                   func() time.Time
	lastOrphanSweep       time.Time
}

func NewSupervisor(root string, host HostKind, store *Store, runner Runner) *Supervisor {
	if runner == nil {
		runner = ExecRunner{}
	}
	supervisor := &Supervisor{
		root:                  root,
		host:                  host,
		store:                 store,
		runner:                runner,
		processManager:        ExecProcessManager{},
		healthProber:          NewDefaultHealthProber(runner),
		reconcileWake:         make(chan struct{}, 1),
		processes:             map[string]ManagedProcess{},
		virtualMachines:       map[string]VirtualMachine{},
		driveMounts:           map[string]ManagedProcess{},
		now:                   func() time.Time { return time.Now().UTC() },
		endpointAdvertiseHost: "127.0.0.1",
	}
	supervisor.engines = NewEngineRegistry()
	supervisor.containerEngines = NewContainerEngineRegistry()
	supervisor.vmManagers = map[VMHypervisor]VirtualMachineManager{
		HypervisorQEMU: NewQEMUManager(nil),
	}
	supervisor.applicationController = NewApplicationController(store, supervisor.containerEngines)
	supervisor.applicationController.SetRoot(root)
	return supervisor
}

func (s *Supervisor) SetEndpointAdvertiseHost(host string) {
	host = strings.TrimSpace(host)
	if host != "" {
		s.endpointAdvertiseHost = host
	}
}

func (s *Supervisor) SetDesired(workload Manifest, desired WorkloadStatus) (State, error) {
	if desired != StatusRunning && desired != StatusStopped {
		return State{}, fmt.Errorf("desired status must be running or stopped")
	}
	if _, err := s.driverFor(workload); err != nil {
		return s.store.SetStatus(workload.ID, StatusUnsupported, err.Error()), err
	}
	state := s.store.SetDesiredStatus(workload.ID, desired)
	state = s.store.SetStatus(
		workload.ID,
		state.Status,
		fmt.Sprintf("desired state is %s; awaiting reconciliation", desired),
	)
	select {
	case s.reconcileWake <- struct{}{}:
	default:
	}
	return state, nil
}

func (s *Supervisor) WakeReconciler() {
	select {
	case s.reconcileWake <- struct{}{}:
	default:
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

func (s *Supervisor) SetHealthProber(prober HealthProber) {
	if prober == nil {
		prober = NewDefaultHealthProber(s.runner)
	}
	s.reconcileMu.Lock()
	s.healthProber = prober
	s.reconcileMu.Unlock()
}

func (s *Supervisor) SetOCIRuntime(engines *EngineRegistry, containers *ContainerEngineRegistry) {
	if engines == nil {
		engines = NewEngineRegistry()
	}
	if containers == nil {
		containers = NewContainerEngineRegistry()
	}
	s.reconcileMu.Lock()
	s.engines = engines
	s.containerEngines = containers
	s.applicationController = NewApplicationController(s.store, containers)
	s.applicationController.SetRoot(s.root)
	s.reconcileMu.Unlock()
}

func (s *Supervisor) Start(ctx context.Context, workload Manifest) (State, error) {
	s.store.ResetRestart(workload.ID)

	driver, err := s.driverFor(workload)
	if err != nil {
		return s.store.SetStatus(workload.ID, StatusUnsupported, err.Error()), err
	}
	s.store.SetDesiredStatus(workload.ID, StatusRunning)
	if driver.Kind == DriverOCI || driver.Kind == DriverDevContainer {
		return s.startOCIWorkload(ctx, workload, driver)
	}
	if driver.Kind == DriverProcess && managesLongRunningProcess(driver) {
		return s.startManagedProcess(workload, driver)
	}
	if driver.Kind == DriverVirtualMachine {
		if isExternalVMHypervisor(driver.Hypervisor) {
			return s.runExternalVMCommand(ctx, workload, driver)
		}
		return s.startVirtualMachine(ctx, workload, driver)
	}

	s.store.SetStatus(workload.ID, StatusStarting, "starting workload")
	out, err := s.runDriver(ctx, driver, "start")
	if len(out) > 0 {
		s.store.AppendLog(workload.ID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(workload.ID, "start failed: %v", err)
		if driver.Kind == DriverProcess {
			s.store.SetDesiredStatus(workload.ID, StatusStopped)
		}
		return s.store.SetStatus(workload.ID, StatusFailed, err.Error()), err
	}
	if driver.Kind == DriverProcess {
		s.store.SetDesiredStatus(workload.ID, StatusStopped)
		return s.store.SetStatus(workload.ID, StatusStopped, "one-shot process completed"), nil
	}
	if hasHealthProbe(workload) {
		s.store.RecordHealth(workload.ID, HealthStarting, "waiting for health probe")
		return s.store.SetStatus(workload.ID, StatusStarting, "workload started; waiting for health probe"), nil
	}
	return s.store.SetStatus(workload.ID, StatusRunning, "workload running"), nil
}

func (s *Supervisor) Stop(ctx context.Context, workload Manifest) (State, error) {
	s.store.ResetRestart(workload.ID)

	driver, err := s.driverFor(workload)
	if err != nil {
		return s.store.SetStatus(workload.ID, StatusUnsupported, err.Error()), err
	}
	s.store.SetDesiredStatus(workload.ID, StatusStopped)
	if driver.Kind == DriverProcess && managesLongRunningProcess(driver) {
		return s.stopManagedProcess(ctx, workload.ID, driver)
	}
	if driver.Kind == DriverOCI || driver.Kind == DriverDevContainer {
		return s.stopOCIWorkload(ctx, workload)
	}
	if driver.Kind == DriverVirtualMachine {
		if isExternalVMHypervisor(driver.Hypervisor) {
			// External hypervisors (deploy-command, utm) own their guest as a
			// one-shot command; there is no supervised process handle to stop.
			return s.runExternalVMStop(ctx, workload, driver)
		}
		return s.stopVirtualMachine(ctx, workload.ID, driver)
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
	s.store.ResetRestart(workload.ID)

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

func (s *Supervisor) ReconcileVirtualMachines() {
	for _, state := range s.store.List() {
		if state.VirtualMachine == nil || state.VirtualMachine.Process == nil {
			continue
		}
		switch state.Status {
		case StatusStarting, StatusRunning, StatusStopping:
		default:
			continue
		}
		process, err := s.processManager.Find(state.VirtualMachine.Process.PID, state.VirtualMachine.Process.Identity)
		if err != nil || !process.Alive() {
			message := "virtual machine was not running when xalletd started"
			if err != nil {
				message += ": " + err.Error()
			}
			s.store.SetVirtualMachineExited(state.WorkloadID, StatusFailed, message, nil)
			continue
		}
		s.vmMu.Lock()
		s.virtualMachines[state.WorkloadID] = &qemuVirtualMachine{inner: process}
		s.vmMu.Unlock()
		s.store.SetStatus(state.WorkloadID, StatusRunning, "virtual machine recovered after xalletd restart")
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
	case DriverProcess:
		return s.runProcess(ctx, driver, action)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedDriver, driver.Kind)
	}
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

func (s *Supervisor) startManagedProcess(workload Manifest, driver *Driver) (State, error) {
	workloadID := workload.ID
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
		Environment: mergedEnvironmentOverrides(cloneStringMap(driver.Environment), s.diskEnvironmentForWorkload(workloadID)),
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
	if hasHealthProbe(workload) {
		s.store.RecordHealth(workloadID, HealthStarting, "waiting for health probe")
		state = s.store.SetStatus(workloadID, StatusStarting, "managed process started; waiting for health probe")
	}
	s.store.AppendLog(workloadID, "managed process started with pid %d", process.PID())
	go s.monitorManagedProcess(workload, process, stdout, stderr)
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
	workload Manifest,
	process ManagedProcess,
	stdout, stderr *processLogWriter,
) {
	workloadID := workload.ID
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
		current, _ := s.store.Get(workloadID)
		if state.DesiredStatus == StatusRunning && s.restartAllowed(workload, current) {
			s.scheduleRestart(workload, "managed process exited unexpectedly")
		}
		return
	}
	s.store.AppendLog(workloadID, "managed process exited")
	s.store.SetProcessExited(workloadID, StatusStopped, "managed process exited", exitCode)
	policy := effectiveRestartPolicy(workload)
	current, _ := s.store.Get(workloadID)
	if state.DesiredStatus == StatusRunning && policy.Mode == "always" && s.restartAllowed(workload, current) {
		s.scheduleRestart(workload, "managed process exited")
	} else {
		s.store.SetDesiredStatus(workloadID, StatusStopped)
	}
}

// SetVirtualMachineManagers replaces the registered hypervisor adapters. It is
// primarily used in tests to inject fake adapters.
func (s *Supervisor) SetVirtualMachineManagers(managers map[VMHypervisor]VirtualMachineManager) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	s.vmManagers = make(map[VMHypervisor]VirtualMachineManager, len(managers))
	for hypervisor, manager := range managers {
		s.vmManagers[hypervisor] = manager
	}
}

// ConfigureVMAdapters is the advanced-configuration switch for virtual machine
// backends. It rebuilds the available adapters to exactly the requested set so
// an operator can select qemu, vz, or an external hypervisor (deploy-command,
// utm) per host. Adapters unavailable in this build (vz outside darwin+cgo) are
// simply not registered, leaving the domain's requirement recorded by the
// reconciler as unsupported.
func (s *Supervisor) ConfigureVMAdapters(adapters ...VMHypervisor) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if len(adapters) == 0 {
		return
	}
	configured := make(map[VMHypervisor]VirtualMachineManager, len(adapters))
	for _, hypervisor := range adapters {
		if manager, ok := newVirtualMachineAdapter(hypervisor); ok {
			configured[hypervisor] = manager
		}
	}
	if len(configured) > 0 {
		s.vmManagers = configured
	}
}

// AvailableVMAdapters lists in-process adapters currently enabled on this host.
func (s *Supervisor) AvailableVMAdapters() []VMHypervisor {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	adapters := make([]VMHypervisor, 0, len(s.vmManagers))
	for hypervisor := range s.vmManagers {
		adapters = append(adapters, hypervisor)
	}
	sort.Slice(adapters, func(i, j int) bool { return adapters[i] < adapters[j] })
	return adapters
}

func (s *Supervisor) vmManagerFor(hypervisor VMHypervisor) (VirtualMachineManager, bool) {
	s.reconcileMu.Lock()
	manager, ok := s.vmManagers[hypervisor]
	s.reconcileMu.Unlock()
	return manager, ok
}

func (s *Supervisor) startVirtualMachine(ctx context.Context, workload Manifest, driver *Driver) (State, error) {
	workloadID := workload.ID
	manager, ok := s.vmManagerFor(driver.Hypervisor)
	if !ok {
		err := fmt.Errorf("%w: %s hypervisor has no adapter on this host", ErrUnsupportedDriver, driver.Hypervisor)
		return s.store.SetStatus(workloadID, StatusUnsupported, err.Error()), err
	}

	if machine := s.lookupVirtualMachine(workloadID); machine != nil && machine.Alive() {
		return s.store.SetStatus(workloadID, StatusRunning, "virtual machine already running"), nil
	}

	s.store.SetStatus(workloadID, StatusStarting, "starting virtual machine")
	stdout := newProcessLogWriter(s.store, workloadID, "stdout")
	stderr := newProcessLogWriter(s.store, workloadID, "stderr")

	diskPath := ""
	if attached, ok := s.attachedDiskForWorkload(workloadID); ok {
		if attached.Placement == DiskDrive {
			// Drive-backed disks mount at a host path; a guest share adapter
			// (9p/virtiofs/WebDAV) is a later milestone. The guest boots the
			// driver-declared image and the mount point is injected as env.
			return s.store.SetStatus(workloadID, StatusUnsupported,
				"drive-backed disk attach to a virtual-machine guest share is not yet supported"), ErrDiskUnsupported
		}
		// A managed disk backs this workload; use its image directly instead of
		// provisioning a fresh per-workload disk.
		diskPath = attached.HostPath
		if _, err := os.Stat(diskPath); err != nil {
			s.store.AppendLog(workloadID, "attached disk image missing: %v", err)
			return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
		}
	} else if driver.Disk != "" {
		path, _, diskErr := prepareVirtualMachineDisk(ctx, s.root, workloadID, driver.Disk, vmDiskFormat(driver.Hypervisor), s.runner)
		if diskErr != nil {
			s.store.AppendLog(workloadID, "provision disk failed: %v", diskErr)
			return s.store.SetStatus(workloadID, StatusFailed, diskErr.Error()), diskErr
		}
		diskPath = path
	}

	spec := VMSpec{
		WorkloadID:  workloadID,
		Hypervisor:  driver.Hypervisor,
		Image:       driver.Image,
		Disk:        diskPath,
		Graphics:    vmGraphics(driver.Graphics),
		Cpus:        driver.Resources.CPUs,
		Memory:      driver.Resources.Memory,
		Environment: cloneStringMap(driver.Environment),
		Directory:   s.root,
		Endpoints:   cloneEndpointSpecs(driver.Endpoints),
	}

	machine, err := manager.Start(ctx, spec, stdout, stderr)
	if err != nil {
		s.store.AppendLog(workloadID, "start failed: %v", err)
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}

	s.vmMu.Lock()
	s.virtualMachines[workloadID] = machine
	s.vmMu.Unlock()
	command := qemuSystemBinary(runtime.GOARCH)
	commandArgs, argErr := qemuRuntimeArgs(spec, runtime.GOARCH)
	if argErr != nil {
		commandArgs = nil
	}
	argv := append([]string{command}, commandArgs...)
	state := s.store.SetVirtualMachineStarted(
		workloadID,
		machine.PID(),
		machine.Identity(),
		argv,
		driver.Hypervisor,
		driver.Image,
		diskPath,
	)
	if hasHealthProbe(workload) {
		s.store.RecordHealth(workloadID, HealthStarting, "waiting for health probe")
		state = s.store.SetStatus(workloadID, StatusStarting, "virtual machine started; waiting for health probe")
	}
	s.store.AppendLog(workloadID, "virtual machine started with pid %d", machine.PID())
	go s.monitorVirtualMachine(workload, machine, stdout, stderr)
	return state, nil
}

func (s *Supervisor) stopVirtualMachine(ctx context.Context, workloadID string, driver *Driver) (State, error) {
	machine := s.lookupVirtualMachine(workloadID)
	if machine == nil || !machine.Alive() {
		return s.store.SetVirtualMachineExited(workloadID, StatusStopped, "virtual machine is not running", nil), nil
	}

	s.store.SetStatus(workloadID, StatusStopping, "stopping virtual machine")
	timeout := 10 * time.Second
	if driver.TimeoutSeconds > 0 {
		timeout = time.Duration(driver.TimeoutSeconds) * time.Second
	}
	if err := machine.Stop(ctx, timeout); err != nil {
		s.store.AppendLog(workloadID, "stop failed: %v", err)
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}
	s.removeVirtualMachine(workloadID, machine)
	s.store.AppendLog(workloadID, "virtual machine stopped")
	return s.store.SetVirtualMachineExited(workloadID, StatusStopped, "virtual machine stopped", nil), nil
}

func (s *Supervisor) lookupVirtualMachine(workloadID string) VirtualMachine {
	s.vmMu.Lock()
	machine := s.virtualMachines[workloadID]
	s.vmMu.Unlock()
	if machine != nil {
		return machine
	}
	state, ok := s.store.Get(workloadID)
	if !ok || state.VirtualMachine == nil || state.VirtualMachine.Process == nil || state.VirtualMachine.Process.PID <= 0 {
		return nil
	}
	process, err := s.processManager.Find(state.VirtualMachine.Process.PID, state.VirtualMachine.Process.Identity)
	if err != nil {
		return nil
	}
	machine = &qemuVirtualMachine{inner: process}
	s.vmMu.Lock()
	s.virtualMachines[workloadID] = machine
	s.vmMu.Unlock()
	return machine
}

func (s *Supervisor) removeVirtualMachine(workloadID string, machine VirtualMachine) {
	s.vmMu.Lock()
	if current := s.virtualMachines[workloadID]; current == machine {
		delete(s.virtualMachines, workloadID)
	}
	s.vmMu.Unlock()
}

func (s *Supervisor) monitorVirtualMachine(
	workload Manifest,
	machine VirtualMachine,
	stdout, stderr *processLogWriter,
) {
	workloadID := workload.ID
	err := machine.Wait()
	stdout.Flush()
	stderr.Flush()
	s.removeVirtualMachine(workloadID, machine)
	exitCode := managedProcessExitCode(err)
	state, _ := s.store.Get(workloadID)
	if state.Status == StatusStopping || state.Status == StatusStopped {
		s.store.SetVirtualMachineExited(workloadID, StatusStopped, "virtual machine stopped", exitCode)
		return
	}
	if err != nil {
		s.store.AppendLog(workloadID, "virtual machine exited: %v", err)
		s.store.SetVirtualMachineExited(workloadID, StatusFailed, "virtual machine exited unexpectedly", exitCode)
		current, _ := s.store.Get(workloadID)
		if state.DesiredStatus == StatusRunning && s.restartAllowed(workload, current) {
			s.scheduleRestart(workload, "virtual machine exited unexpectedly")
		}
		return
	}
	s.store.AppendLog(workloadID, "virtual machine exited")
	s.store.SetVirtualMachineExited(workloadID, StatusStopped, "virtual machine exited", exitCode)
	policy := effectiveRestartPolicy(workload)
	current, _ := s.store.Get(workloadID)
	if state.DesiredStatus == StatusRunning && policy.Mode == "always" && s.restartAllowed(workload, current) {
		s.scheduleRestart(workload, "virtual machine exited")
	} else {
		s.store.SetDesiredStatus(workloadID, StatusStopped)
	}
}

func vmGraphics(value string) string {
	if value == "" {
		return "headless"
	}
	return value
}

func (s *Supervisor) observeVMGuestHealth(ctx context.Context, workloadID string, driver *Driver) {
	address, ok := guestHealthAddress(driver)
	if !ok {
		s.store.RecordHealth(workloadID, HealthNotConfigured, "no guest health probe configured")
		return
	}
	if err := probeVMGuest(ctx, address); err != nil {
		s.store.RecordHealth(workloadID, HealthUnhealthy, "guest health probe failed: "+err.Error())
		return
	}
	s.store.RecordHealth(workloadID, HealthHealthy, "guest health probe passed")
}

// VMSnapshotList returns the snapshots recorded on the workload's disk.
func (s *Supervisor) VMSnapshotList(ctx context.Context, workload Manifest) ([]string, error) {
	disk, err := s.vmDiskFor(workload)
	if err != nil {
		return nil, err
	}
	return listVMSnapshots(ctx, disk, s.runner)
}

// VMCreateSnapshot snapshots the workload's disk and prunes beyond the
// configured retention.
func (s *Supervisor) VMCreateSnapshot(ctx context.Context, workload Manifest, name string) error {
	driver, disk, err := s.vmDriverAndDisk(workload)
	if err != nil {
		return err
	}
	retention := 0
	if driver.Snapshot != nil {
		retention = driver.Snapshot.Retention
	}
	return createVMSnapshot(ctx, disk, name, retention, s.runner)
}

// VMRestoreSnapshot applies a snapshot to the workload's disk. It refuses while
// the virtual machine is running because the backing file is live.
func (s *Supervisor) VMRestoreSnapshot(ctx context.Context, workload Manifest, name string) error {
	if machine := s.lookupVirtualMachine(workload.ID); machine != nil && machine.Alive() {
		return fmt.Errorf("stop the virtual machine before restoring a snapshot")
	}
	_, disk, err := s.vmDriverAndDisk(workload)
	if err != nil {
		return err
	}
	return restoreVMSnapshot(ctx, disk, name, s.runner)
}

func (s *Supervisor) vmDriverAndDisk(workload Manifest) (*Driver, string, error) {
	driver, err := s.driverFor(workload)
	if err != nil {
		return nil, "", err
	}
	if driver.Kind != DriverVirtualMachine {
		return nil, "", fmt.Errorf("workload %s is not a virtual machine", workload.ID)
	}
	disk, err := s.vmDiskFor(workload)
	if err != nil {
		return nil, "", err
	}
	return driver, disk, nil
}

func (s *Supervisor) vmDiskFor(workload Manifest) (string, error) {
	state, ok := s.store.Get(workload.ID)
	if ok && state.VirtualMachine != nil && state.VirtualMachine.Disk != "" {
		return state.VirtualMachine.Disk, nil
	}
	driver, err := s.driverFor(workload)
	if err != nil {
		return "", err
	}
	if driver.Kind != DriverVirtualMachine {
		return "", fmt.Errorf("workload %s is not a virtual machine", workload.ID)
	}
	if driver.Disk == "" {
		return "", fmt.Errorf("workload %s has no virtual machine disk", workload.ID)
	}
	return vmDiskPath(s.root, workload.ID), nil
}

func hasHealthProbe(workload Manifest) bool {
	return workload.Health != nil &&
		(strings.TrimSpace(workload.Health.URL) != "" || strings.TrimSpace(workload.Health.Command) != "")
}

func effectiveRestartPolicy(workload Manifest) RestartPolicy {
	policy := workload.Restart
	if policy.Mode == "" {
		policy.Mode = "on-failure"
	}
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 10
	}
	if policy.BaseDelaySeconds <= 0 {
		policy.BaseDelaySeconds = 1
	}
	if policy.MaxDelaySeconds <= 0 {
		policy.MaxDelaySeconds = 60
	}
	if policy.UnhealthyThreshold <= 0 {
		policy.UnhealthyThreshold = 3
	}
	return policy
}

func (s *Supervisor) scheduleRestart(workload Manifest, message string) State {
	state, _ := s.store.Get(workload.ID)
	policy := effectiveRestartPolicy(workload)
	attempt := state.Reconcile.RestartAttempts
	delay := time.Duration(policy.BaseDelaySeconds) * time.Second
	maxDelay := time.Duration(policy.MaxDelaySeconds) * time.Second
	for index := 0; index < attempt && delay < maxDelay; index++ {
		if delay > maxDelay/2 {
			delay = maxDelay
			break
		}
		delay *= 2
	}
	if maxDelay > 0 && delay > maxDelay {
		delay = maxDelay
	}
	return s.store.ScheduleRestart(workload.ID, message, s.now().Add(delay))
}

func (s *Supervisor) removeManagedProcess(workloadID string, process ManagedProcess) {
	s.processMu.Lock()
	if current := s.processes[workloadID]; current == process {
		delete(s.processes, workloadID)
	}
	s.processMu.Unlock()
}
