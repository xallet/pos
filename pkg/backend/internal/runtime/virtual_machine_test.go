package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	networkprotocol "github.com/xallet/xallet/protocol/network"
	pluginprotocol "github.com/xallet/xallet/protocol/plugin"
)

type fakeVM struct {
	mu        sync.Mutex
	pid       int
	alive     bool
	identity  string
	stopCalls int
	waited    chan error
	once      sync.Once
}

func (m *fakeVM) PID() int { return m.pid }

func (m *fakeVM) Identity() string {
	if m.identity == "" {
		return "fake-vm"
	}
	return m.identity
}

func (m *fakeVM) Alive() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.alive
}

func (m *fakeVM) Wait() error { return <-m.waited }

func (m *fakeVM) Stop(context.Context, time.Duration) error {
	m.mu.Lock()
	m.stopCalls++
	m.mu.Unlock()
	m.complete(errors.New("terminated"))
	return nil
}

func (m *fakeVM) complete(err error) {
	m.once.Do(func() {
		m.mu.Lock()
		m.alive = false
		m.mu.Unlock()
		m.waited <- err
	})
}

type fakeVirtualMachineManager struct {
	mu         sync.Mutex
	hypervisor VMHypervisor
	available  bool
	starts     []VMSpec
	nextPID    int
	machines   map[int]*fakeVM
	startErr   error
}

func newFakeVirtualMachineManager(hypervisor VMHypervisor) *fakeVirtualMachineManager {
	return &fakeVirtualMachineManager{
		hypervisor: hypervisor,
		available:  true,
		nextPID:    5000,
		machines:   map[int]*fakeVM{},
	}
}

func (m *fakeVirtualMachineManager) Hypervisor() VMHypervisor { return m.hypervisor }

func (m *fakeVirtualMachineManager) Available() bool { return m.available }

func (m *fakeVirtualMachineManager) Start(_ context.Context, spec VMSpec, stdout, stderr io.Writer) (VirtualMachine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.startErr != nil {
		return nil, m.startErr
	}
	m.nextPID++
	machine := &fakeVM{pid: m.nextPID, alive: true, waited: make(chan error, 1)}
	m.starts = append(m.starts, spec)
	m.machines[machine.pid] = machine
	return machine, nil
}

type fakeRecoverableVirtualMachineManager struct {
	*fakeVirtualMachineManager
	packageID    string
	recoverCalls []struct {
		loadID    string
		machineID string
	}
}

func (m *fakeRecoverableVirtualMachineManager) PackageID() string { return m.packageID }

func (m *fakeRecoverableVirtualMachineManager) Recover(_ context.Context, loadID, machineID string) (VirtualMachine, error) {
	m.recoverCalls = append(m.recoverCalls, struct {
		loadID    string
		machineID string
	}{loadID: loadID, machineID: machineID})
	return &fakeVM{pid: 7101, alive: true, identity: machineID, waited: make(chan error, 1)}, nil
}

func virtualMachineTestLoad(hypervisor VMHypervisor) Manifest {
	return Manifest{
		ID:        "22222222-2222-4222-8222-222222222222",
		ServiceID: "vm-test",
		Name:      "VM Test",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:       DriverVirtualMachine,
					Image:      "xallet-vm/ubuntu:24.04",
					Hypervisor: hypervisor,
					Disk:       "40G",
					Graphics:   "headless",
				},
			},
		},
	}
}

func TestSupervisorManagesVirtualMachineLifecycle(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorQEMU)
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeVirtualMachineManager(HypervisorQEMU)
	supervisor := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetVirtualMachineManagers(map[VMHypervisor]VirtualMachineManager{
		HypervisorQEMU: manager,
	})

	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("start virtual machine: %v", err)
	}
	if state.Status != StatusRunning || state.VirtualMachine == nil || state.VirtualMachine.Process == nil {
		t.Fatalf("expected running VM state, got %+v", state)
	}
	if state.VirtualMachine.Hypervisor != HypervisorQEMU ||
		state.VirtualMachine.Image != "xallet-vm/ubuntu:24.04" ||
		!strings.HasSuffix(state.VirtualMachine.Disk, "vm-disk.img") {
		t.Fatalf("VM metadata not persisted: %+v", state.VirtualMachine)
	}
	if len(manager.starts) != 1 {
		t.Fatalf("expected one VM start, got %d", len(manager.starts))
	}
	spec := manager.starts[0]
	if spec.Hypervisor != HypervisorQEMU || spec.LoadID != load.ID || spec.Graphics != "headless" {
		t.Fatalf("unexpected VM spec: %+v", spec)
	}

	state, err = supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("repeat start virtual machine: %v", err)
	}
	if state.Status != StatusRunning || len(manager.starts) != 1 {
		t.Fatalf("repeat start created a duplicate VM: state=%+v starts=%d", state, len(manager.starts))
	}

	state, err = supervisor.Stop(context.Background(), load)
	if err != nil {
		t.Fatalf("stop virtual machine: %v", err)
	}
	if state.Status != StatusStopped || state.DesiredStatus != StatusStopped {
		t.Fatalf("expected stopped VM state, got %+v", state)
	}
	machine := manager.machines[state.VirtualMachine.Process.PID]
	if machine.stopCalls != 1 || machine.Alive() {
		t.Fatalf("expected one real VM stop, got calls=%d alive=%v", machine.stopCalls, machine.Alive())
	}
}

func TestSupervisorRejectsUnsupportedHypervisor(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorVirtualization)
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeVirtualMachineManager(HypervisorQEMU)
	supervisor := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetVirtualMachineManagers(map[VMHypervisor]VirtualMachineManager{
		HypervisorQEMU: manager,
	})

	state, err := supervisor.Start(context.Background(), load)
	if err == nil {
		t.Fatalf("expected unsupported hypervisor error, got %+v", state)
	}
	if state.Status != StatusUnsupported {
		t.Fatalf("expected unsupported status, got %+v", state)
	}
}

func TestSupervisorMarksUnavailableHypervisorUnsupported(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorQEMU)
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	manager := newFakeVirtualMachineManager(HypervisorQEMU)
	manager.available = false
	supervisor := newDiskTestSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetVirtualMachineManagers(map[VMHypervisor]VirtualMachineManager{
		HypervisorQEMU: manager,
	})
	store.SetDesiredStatus(load.ID, StatusRunning)

	supervisor.reconcileVirtualMachine(context.Background(), load, load.Hosts[HostDesktop].Driver)

	state, _ := store.Get(load.ID)
	if state.Status != StatusUnsupported {
		t.Fatalf("expected unsupported status for unavailable hypervisor, got %+v", state)
	}
}

func TestSupervisorReconciledPersistedVirtualMachine(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorQEMU)
	catalog := NewCatalog([]Manifest{load})
	statePath := filepath.Join(t.TempDir(), "state.json")
	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	store.SetVirtualMachineStarted(load.ID, 5101, "fake-process", []string{"qemu-system-x86_64"}, HypervisorQEMU, "xallet-vm/ubuntu:24.04", "40G")
	if err := store.ControlPlane().Close(); err != nil {
		t.Fatalf("close first control plane: %v", err)
	}

	restored, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	defer restored.ControlPlane().Close()
	processManager := newFakeProcessManager()
	processManager.processes[5101] = &fakeManagedProcess{pid: 5101, alive: true, waited: make(chan error, 1)}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, restored, &fakeRunner{})
	supervisor.SetProcessManager(processManager)
	supervisor.ReconcileVirtualMachines()

	state, _ := restored.Get(load.ID)
	if state.Status != StatusRunning || state.VirtualMachine == nil || state.VirtualMachine.Process.PID != 5101 {
		t.Fatalf("expected reconciled running VM, got %+v", state)
	}
}

func TestSupervisorReconcilesPackageVirtualMachineThroughOrganizer(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorQEMU)
	catalog := NewCatalog([]Manifest{load})
	statePath := filepath.Join(t.TempDir(), "state.json")
	store, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("create persistent store: %v", err)
	}
	store.SetVirtualMachineStartedForPackage(
		load.ID, 5101, "package-machine", []string{}, HypervisorQEMU,
		"xallet-vm/ubuntu:24.04", "40G", "xallet.io/virtualizer-organizer", "package-machine-7",
	)
	if err := store.ControlPlane().Close(); err != nil {
		t.Fatalf("close first control plane: %v", err)
	}

	restored, err := NewPersistentStore(HostDesktop, catalog, statePath)
	if err != nil {
		t.Fatalf("restore persistent store: %v", err)
	}
	defer restored.ControlPlane().Close()
	processManager := newFakeProcessManager()
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, restored, &fakeRunner{})
	supervisor.SetProcessManager(processManager)
	manager := &fakeRecoverableVirtualMachineManager{
		fakeVirtualMachineManager: newFakeVirtualMachineManager(HypervisorQEMU),
		packageID:                 "xallet.io/virtualizer-organizer",
	}
	supervisor.reconcileMu.Lock()
	supervisor.vmPackageManagers[HypervisorQEMU] = manager
	supervisor.reconcileMu.Unlock()
	supervisor.SetVirtualizerPackageFallback(false)

	supervisor.ReconcileVirtualMachines()

	state, _ := restored.Get(load.ID)
	if state.Status != StatusRunning || state.VirtualMachine == nil || state.VirtualMachine.PackageID != "xallet.io/virtualizer-organizer" || state.VirtualMachine.MachineID != "package-machine-7" {
		t.Fatalf("expected Package-owned VM reconciliation, got %+v", state)
	}
	if len(manager.recoverCalls) != 1 || manager.recoverCalls[0].loadID != load.ID || manager.recoverCalls[0].machineID != "package-machine-7" {
		t.Fatalf("unexpected Package recovery calls: %+v", manager.recoverCalls)
	}
	if len(processManager.processes) != 0 {
		t.Fatalf("Package-owned VM reconciliation inspected the host process manager: %+v", processManager.processes)
	}
}

func TestQEMURuntimeArgs(t *testing.T) {
	spec := VMSpec{
		LoadID:   "vm-1",
		Image:    "xallet-vm/ubuntu:24.04",
		Disk:     "/data/vm-1.qcow2",
		Graphics: "headless",
		Cpus:     "4",
		Memory:   "8G",
	}
	args, err := qemuRuntimeArgs(spec, "amd64")
	if err != nil {
		t.Fatalf("build qemu args: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, wanted := range []string{"-m", "8G", "-smp", "4", "vm-1.qcow2", "qcow2"} {
		if !strings.Contains(joined, wanted) {
			t.Fatalf("qemu args missing %q: %s", wanted, joined)
		}
	}

	byImage, err := qemuRuntimeArgs(VMSpec{LoadID: "vm-2", Image: "xallet-vm/debian", Graphics: "vnc"}, "arm64")
	if err != nil {
		t.Fatalf("qemu args by image: %v", err)
	}
	if !strings.Contains(strings.Join(byImage, " "), "-snapshot") {
		t.Fatalf("image-only boot should be snapshot: %v", byImage)
	}
	forwardedVNC, err := qemuRuntimeArgs(VMSpec{
		LoadID: "vm-4", Image: "xallet-vm/debian", Graphics: "vnc",
		Endpoints: map[string]EndpointSpec{"vnc": {Target: 5900, Published: 15900}},
	}, "amd64")
	if err != nil || !strings.Contains(strings.Join(forwardedVNC, " "), "vnc=127.0.0.1:10000") {
		t.Fatalf("configured VNC args = %v, %v", forwardedVNC, err)
	}

	if _, err := qemuRuntimeArgs(VMSpec{LoadID: "vm-3"}, "amd64"); err == nil {
		t.Fatal("expected error when no image or disk")
	}
}

func TestVMDiskFormat(t *testing.T) {
	if format := vmDiskFormat(HypervisorVirtualization); format != "raw" {
		t.Fatalf("vz should use raw, got %q", format)
	}
	for _, hypervisor := range []VMHypervisor{HypervisorQEMU, HypervisorLima, HypervisorUTM, HypervisorDeployCommand} {
		if format := vmDiskFormat(hypervisor); format != "qcow2" {
			t.Fatalf("%s should use qcow2, got %q", hypervisor, format)
		}
	}
}

func TestGuestHealthAddress(t *testing.T) {
	driver := &Driver{
		GuestHealth: &GuestHealthSpec{Kind: "ssh", Port: 2222},
		Endpoints:   map[string]EndpointSpec{"api": {Target: 80, Published: 8080}},
	}
	address, ok := guestHealthAddress(driver)
	if !ok || address != "127.0.0.1:2222" {
		t.Fatalf("expected guest health port first, got %q %t", address, ok)
	}

	driver.GuestHealth = nil
	address, ok = guestHealthAddress(driver)
	if !ok || address != "127.0.0.1:8080" {
		t.Fatalf("expected endpoint fallback, got %q %t", address, ok)
	}
}

func TestQEMUNetArgsHostForwarding(t *testing.T) {
	spec := VMSpec{
		Endpoints: map[string]EndpointSpec{
			"api": {Target: 80, Published: 8080},
			"ssh": {Target: 22},
		},
	}
	args := qemuNetArgs(spec)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "hostfwd=tcp:127.0.0.1:8080-:80") {
		t.Fatalf("missing published hostfwd: %s", joined)
	}
	if !strings.Contains(joined, "hostfwd=tcp:127.0.0.1:22-:22") {
		t.Fatalf("missing implied hostfwd: %s", joined)
	}
	if !strings.Contains(joined, "virtio-net-pci") {
		t.Fatalf("missing NIC device: %s", joined)
	}
}

func TestQEMUNetArgsDoesNotForwardVNCGraphicsPort(t *testing.T) {
	t.Parallel()

	args := qemuNetArgs(VMSpec{
		Graphics: "vnc",
		Endpoints: map[string]EndpointSpec{
			"vnc": {Target: 5900},
			"ssh": {Target: 22, Published: 10022},
		},
	})
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "5900-:5900") || !strings.Contains(joined, "10022-:22") {
		t.Fatalf("unexpected VNC network forwarding: %s", joined)
	}
}

func TestSupervisorRunsVMDeployCommand(t *testing.T) {
	load := Manifest{
		ID:        "33333333-3333-4333-8333-333333333333",
		ServiceID: "vm-deploy",
		Name:      "VM Deploy",
		Hosts: map[HostKind]HostTarget{
			HostDesktop: {
				Enabled: true,
				Driver: &Driver{
					Kind:       DriverVirtualMachine,
					Hypervisor: HypervisorDeployCommand,
					Image:      "remote-vm/image",
					Command:    "limactl start template",
				},
			},
		},
	}
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	runner := &fakeRunner{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, runner)
	plugin := &recordingVirtualizerActionPackage{}
	supervisor.plugins.Register(plugin)
	supervisor.configureVirtualizerOrganizerPackagesLocked([]PluginManifest{
		{ID: plugin.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
			Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
			Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove},
			Provides:     []string{"virtualizer.lifecycle"}},
	})

	state, err := supervisor.Start(context.Background(), load)
	if err != nil {
		t.Fatalf("deploy virtual machine: %v", err)
	}
	if state.Status != StatusStopped {
		t.Fatalf("expected one-shot deploy to finish stopped, got %+v", state)
	}
	if len(plugin.invocations) != 1 || plugin.invocations[0].Operation != pluginprotocol.OperationApply || len(runner.calls) != 0 {
		t.Fatalf("expected external VM action to run through Organizer Package, invocations=%+v runner=%v", plugin.invocations, runner.calls)
	}
}

func TestSupervisorObservesGuestHealth(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	defer listener.Close()

	load := virtualMachineTestLoad(HypervisorQEMU)
	catalog := NewCatalog([]Manifest{load})
	store := NewStore(HostDesktop, catalog)
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	driver := &Driver{
		Kind:        DriverVirtualMachine,
		Hypervisor:  HypervisorQEMU,
		Image:       "xallet-vm/ubuntu:24.04",
		GuestHealth: &GuestHealthSpec{Kind: "tcp", Port: port},
	}

	supervisor.observeVMGuestHealth(context.Background(), load.ID, driver)
	healthy, _ := store.Get(load.ID)
	if healthy.Health.Status != HealthHealthy {
		t.Fatalf("expected healthy guest, got %+v", healthy.Health)
	}

	supervisor.observeVMGuestHealth(context.Background(), load.ID, &Driver{GuestHealth: &GuestHealthSpec{Kind: "tcp", Port: 1}})
	unhealthy, _ := store.Get(load.ID)
	if unhealthy.Health.Status != HealthUnhealthy {
		t.Fatalf("expected unhealthy guest, got %+v", unhealthy.Health)
	}
}

func TestSupervisorRoutesGuestHealthThroughNetworkOrganizer(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorQEMU)
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	network := &recordingNetworkPackage{}
	supervisor.plugins.Register(network)
	supervisor.SetPlugin(&recordingHostBrokerPackage{allowed: true})
	supervisor.configureNetworkObserverPackagesLocked([]PluginManifest{{
		ID: network.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth}, Provides: []string{"network.probe"},
	}})
	supervisor.SetNetworkPackageFallback(false)

	supervisor.observeVMGuestHealth(context.Background(), load.ID, &Driver{GuestHealth: &GuestHealthSpec{Kind: "tcp", Port: 2222}})
	state, _ := store.Get(load.ID)
	if state.Health.Status != HealthHealthy {
		t.Fatalf("expected Network Organizer guest health result, got %+v", state.Health)
	}
	var request networkprotocol.Request
	if err := json.Unmarshal(network.invocation.Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Operation != networkprotocol.OperationProbeTCP || request.Address != "127.0.0.1:2222" {
		t.Fatalf("guest health did not cross the typed Network Organizer boundary: %+v", request)
	}
	if len(network.invocation.HostDecisions) != 1 || network.invocation.HostDecisions[0].Permit == nil {
		t.Fatalf("guest health did not receive a Host Broker permit: %+v", network.invocation.HostDecisions)
	}
}

func TestSupervisorDoesNotFallbackToDirectGuestNetworkProbeInComposedRuntime(t *testing.T) {
	load := virtualMachineTestLoad(HypervisorQEMU)
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetNetworkPackageFallback(false)

	supervisor.observeVMGuestHealth(context.Background(), load.ID, &Driver{GuestHealth: &GuestHealthSpec{Kind: "tcp", Port: 2222}})
	state, _ := store.Get(load.ID)
	if state.Health.Status != HealthUnhealthy || !strings.Contains(state.Health.Message, "active composition") {
		t.Fatalf("expected missing Network Organizer to block guest health probing, got %+v", state.Health)
	}
}

func TestQEMURuntimeArgsEnableQMPWithDirectory(t *testing.T) {
	args, err := qemuRuntimeArgs(VMSpec{
		LoadID:    "vm-qmp",
		Image:     "xallet-vm/ubuntu:24.04",
		Directory: "/tmp/vm-qmp",
	}, "amd64")
	if err != nil {
		t.Fatalf("build qemu args: %v", err)
	}
	want := "unix:/tmp/vm-qmp/qmp.sock,server=on,wait=off"
	if !contains(args, "-qmp", want) {
		t.Fatalf("expected -qmp %q, got: %v", want, args)
	}
}

func TestQEMURuntimeArgsNoQMPWithoutDirectory(t *testing.T) {
	args, err := qemuRuntimeArgs(VMSpec{LoadID: "vm-x", Image: "img"}, "amd64")
	if err != nil {
		t.Fatalf("build qemu args: %v", err)
	}
	for _, arg := range args {
		if arg == "-qmp" {
			t.Fatalf("unexpected -qmp when directory unset: %v", args)
		}
	}
	if qemuQMPSocket("") != "" {
		t.Fatal("expected empty qmp socket without directory")
	}
}

func TestQMPPowerdown(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "qmp.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()

	serverErr := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverErr <- err
			return
		}
		defer conn.Close()
		if _, err := fmt.Fprintln(conn, `{"return":{}}`); err != nil {
			serverErr <- err
			return
		}
		reader := bufio.NewReader(conn)
		line, err := reader.ReadString('\n')
		if err != nil {
			serverErr <- err
			return
		}
		if !strings.Contains(line, "qmp_capabilities") {
			serverErr <- fmt.Errorf("expected capabilities command, got %s", line)
			return
		}
		if _, err := fmt.Fprintln(conn, `{"return":{}}`); err != nil {
			serverErr <- err
			return
		}
		line, err = reader.ReadString('\n')
		if err != nil {
			serverErr <- err
			return
		}
		if !strings.Contains(line, "system_powerdown") {
			serverErr <- fmt.Errorf("expected system_powerdown, got %s", line)
			return
		}
		if _, err := fmt.Fprintln(conn, `{"return":{}}`); err != nil {
			serverErr <- err
			return
		}
		serverErr <- nil
	}()

	if err := qmpPowerdown(socket); err != nil {
		t.Fatalf("powerdown: %v", err)
	}
	if err := <-serverErr; err != nil {
		t.Fatalf("server: %v", err)
	}
}

func TestQMPPowerdownUnreachable(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "missing.sock")
	if qmpPowerdown(socket) == nil {
		t.Fatal("expected error connecting to missing qmp socket")
	}
}

func contains(args []string, name, value string) bool {
	for i, arg := range args {
		if arg == name && i+1 < len(args) && args[i+1] == value {
			return true
		}
	}
	return false
}
