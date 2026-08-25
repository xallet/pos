// Package virtualizerorganizer is the standalone Organizer Package that
// executes declared virtualizer lifecycle commands.
package virtualizerorganizer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	virtualizerprotocol "github.com/akive/xallet/backend/protocol/virtualizer"
)

const (
	DefaultPluginID      = "xallet.io/virtualizer-organizer"
	DefaultPluginVersion = "0.1.0"
)

type CommandRunner interface {
	Run(context.Context, string, string, ...string) ([]byte, error)
}

// RunningMachine is the small lifecycle surface the virtualizer Organizer
// keeps for a local guest. The runtime receives identity and state only; the
// Package retains the native process or framework handle.
type RunningMachine interface {
	PID() int
	Alive() bool
	Stop(context.Context) error
	Wait() error
	ExitCode() *int
}

type MachineRunner interface {
	Start(context.Context, virtualizerprotocol.Request) (RunningMachine, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, directory, binary string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, binary, args...)
	if strings.TrimSpace(directory) != "" {
		command.Dir = directory
	}
	command.Env = os.Environ()
	return command.CombinedOutput()
}

type Config struct {
	PluginID string
	Version  string
	Runner   CommandRunner
	Machine  MachineRunner
}

type Handler struct {
	config   Config
	mu       sync.Mutex
	machines map[string]RunningMachine
}

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	if config.Machine == nil {
		config.Machine = ExecMachineRunner{}
	}
	return Handler{config: config, machines: make(map[string]RunningMachine)}
}

func (h *Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

// Close stops all local guests before the Package process exits. This keeps a
// persistent Organizer shutdown from orphaning native hypervisor processes.
func (h *Handler) Close(ctx context.Context) error {
	if h == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	h.mu.Lock()
	machines := make([]RunningMachine, 0, len(h.machines))
	for loadID, machine := range h.machines {
		machines = append(machines, machine)
		delete(h.machines, loadID)
	}
	h.mu.Unlock()
	var firstErr error
	for _, machine := range machines {
		stopContext, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := machine.Stop(stopContext)
		cancel()
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (h *Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Package %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("virtualizer Organizer supports Organizer operations, not %s", request.Kind))
	}
	if request.Operation == pluginprotocol.OperationHealth {
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "virtualizer Organizer is ready"})
	}
	if request.Operation != pluginprotocol.OperationApply && request.Operation != pluginprotocol.OperationRemove && request.Operation != pluginprotocol.OperationObserve {
		return pluginprotocol.ErrorResponse(request, errors.New("virtualizer Organizer supports apply, remove, observe, and health"))
	}
	var input virtualizerprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("virtualizer Organizer request payload is invalid"))
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if input.RequestID == "" {
		input.RequestID = requestID(request)
	}
	// ProcessPlugin supplies the resolved host working directory in the
	// envelope. It is authoritative over the relative intent value.
	if strings.TrimSpace(request.WorkDir) != "" {
		input.WorkingDir = request.WorkDir
	}
	if expected := pluginOperationFor(input.Operation); expected != request.Operation {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("virtualizer operation %q must use %s", input.Operation, expected))
	}
	result, err := h.execute(ctx, request, input)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("virtualizer Organizer operation failed"))
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("virtualizer Organizer response encoding failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "ready", Payload: payload, Message: result.Message})
}

func (h *Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"virtualizer.lifecycle", "virtualizer.disk", "virtualizer.machine"}, Permissions: []string{"process", "filesystem:project"},
	}
}

func (h *Handler) execute(parent context.Context, request pluginprotocol.Request, input virtualizerprotocol.Request) (virtualizerprotocol.Response, error) {
	base := virtualizerprotocol.Response{Protocol: virtualizerprotocol.Version, RequestID: input.RequestID, OK: true}
	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	} else {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	if isDiskOperation(input.Operation) {
		return h.executeDisk(ctx, base, input)
	}
	if isMachineOperation(input.Operation) {
		return h.executeMachine(ctx, base, input)
	}
	command, args, err := commandFor(input)
	if err != nil {
		return base, err
	}
	if command == "" {
		base.Message = "no virtualizer removal command configured"
		base.Completed = input.Operation == virtualizerprotocol.OperationRemove
		return base, nil
	}
	workingDir := strings.TrimSpace(input.WorkingDir)
	if workingDir != "" {
		workingDir = filepath.Clean(workingDir)
	}
	if _, err := h.config.Runner.Run(ctx, workingDir, command, args...); err != nil {
		return base, err
	}
	base.Accepted = true
	base.Completed = input.OneShot
	if input.Operation == virtualizerprotocol.OperationRemove {
		base.Message = "virtualizer removal accepted"
	} else {
		base.Message = "virtualizer deployment accepted"
	}
	return base, nil
}

func commandFor(input virtualizerprotocol.Request) (string, []string, error) {
	command := input.Command
	args := input.Args
	if input.Operation == virtualizerprotocol.OperationRemove {
		command = input.RemoveCommand
		args = input.RemoveArgs
	}
	fields := strings.Fields(strings.TrimSpace(command))
	if len(fields) == 0 {
		if input.Hypervisor == "utm" {
			name := utmInstanceName(input.Image)
			if input.Operation == virtualizerprotocol.OperationRemove {
				return "utmctl", []string{"stop", name}, nil
			}
			return "utmctl", []string{"boot", name}, nil
		}
		if input.Operation == virtualizerprotocol.OperationRemove {
			return "", nil, nil
		}
		return "", nil, errors.New("virtualizer deploy command is not configured")
	}
	if len(args) > 0 {
		fields = append(fields, args...)
	}
	return fields[0], append([]string(nil), fields[1:]...), nil
}

func utmInstanceName(image string) string {
	name := strings.TrimSpace(image)
	if name == "" {
		name = "xallet"
	}
	return strings.NewReplacer("/", "-", "\\", "-", ":", "-", "..", "_").Replace(name)
}

func pluginOperationFor(operation virtualizerprotocol.Operation) string {
	if operation == virtualizerprotocol.OperationRemove || operation == virtualizerprotocol.OperationMachineStop {
		return pluginprotocol.OperationRemove
	}
	if operation == virtualizerprotocol.OperationDiskInfo || operation == virtualizerprotocol.OperationSnapshotList || operation == virtualizerprotocol.OperationMachineStatus {
		return pluginprotocol.OperationObserve
	}
	return pluginprotocol.OperationApply
}

func isMachineOperation(operation virtualizerprotocol.Operation) bool {
	switch operation {
	case virtualizerprotocol.OperationMachineStart, virtualizerprotocol.OperationMachineStop, virtualizerprotocol.OperationMachineStatus:
		return true
	default:
		return false
	}
}

func isDiskOperation(operation virtualizerprotocol.Operation) bool {
	switch operation {
	case virtualizerprotocol.OperationDiskCreate, virtualizerprotocol.OperationDiskDelete, virtualizerprotocol.OperationDiskInfo,
		virtualizerprotocol.OperationDiskResize, virtualizerprotocol.OperationSnapshotCreate,
		virtualizerprotocol.OperationSnapshotList, virtualizerprotocol.OperationSnapshotRestore:
		return true
	default:
		return false
	}
}

func (h *Handler) executeMachine(ctx context.Context, base virtualizerprotocol.Response, input virtualizerprotocol.Request) (virtualizerprotocol.Response, error) {
	loadID := strings.TrimSpace(input.LoadID)
	if loadID == "" {
		return base, errors.New("virtual machine load id is required")
	}
	base.MachineID = loadID

	switch input.Operation {
	case virtualizerprotocol.OperationMachineStart:
		h.mu.Lock()
		machine := h.machines[loadID]
		if machine != nil && machine.Alive() {
			base = machineResponse(base, machine)
			h.mu.Unlock()
			base.Accepted, base.Completed = true, false
			base.Message = "virtual machine is already running"
			return base, nil
		}
		if machine != nil {
			delete(h.machines, loadID)
		}
		h.mu.Unlock()

		machine, err := h.config.Machine.Start(ctx, input)
		if err != nil {
			return base, err
		}
		h.mu.Lock()
		h.machines[loadID] = machine
		h.mu.Unlock()
		base = machineResponse(base, machine)
		base.Accepted, base.Completed = true, false
		base.Message = "virtual machine started"
		return base, nil

	case virtualizerprotocol.OperationMachineStop:
		h.mu.Lock()
		machine := h.machines[loadID]
		h.mu.Unlock()
		if machine == nil || !machine.Alive() {
			base.Exited, base.Completed, base.Accepted = true, true, true
			base.Message = "virtual machine is not running"
			return base, nil
		}
		if err := machine.Stop(ctx); err != nil {
			return base, err
		}
		h.mu.Lock()
		delete(h.machines, loadID)
		h.mu.Unlock()
		base = machineResponse(base, machine)
		base.Exited, base.Completed, base.Accepted = true, true, true
		base.Alive = false
		base.Message = "virtual machine stopped"
		return base, nil

	case virtualizerprotocol.OperationMachineStatus:
		h.mu.Lock()
		machine := h.machines[loadID]
		h.mu.Unlock()
		if machine == nil {
			base.Exited, base.Completed = true, true
			base.Message = "virtual machine is not tracked"
			return base, nil
		}
		base = machineResponse(base, machine)
		base.Completed = true
		return base, nil
	default:
		return base, errors.New("unsupported virtual machine operation")
	}
}

func machineResponse(base virtualizerprotocol.Response, machine RunningMachine) virtualizerprotocol.Response {
	base.PID = machine.PID()
	base.Alive = machine.Alive()
	base.Exited = !base.Alive
	base.ExitCode = machine.ExitCode()
	return base
}

// ExecMachineRunner owns QEMU mechanics inside the Organizer Package. The
// runtime never constructs a native hypervisor command for Package-backed
// loads.
type ExecMachineRunner struct{}

func (ExecMachineRunner) Start(ctx context.Context, input virtualizerprotocol.Request) (RunningMachine, error) {
	if strings.TrimSpace(input.Hypervisor) == "vz" {
		return startVZMachine(ctx, input)
	}
	if strings.TrimSpace(input.Hypervisor) != "qemu" {
		return nil, fmt.Errorf("virtualizer Organizer does not provide local hypervisor %q", input.Hypervisor)
	}
	args, qmpSocket, err := qemuArgs(input, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	if qmpSocket != "" {
		if err := os.MkdirAll(filepath.Dir(qmpSocket), 0o700); err != nil {
			return nil, fmt.Errorf("prepare QEMU monitor directory: %w", err)
		}
	}
	// The request context governs admission and setup; it must not be attached
	// to the guest process because the Package request completes while the
	// guest remains supervised.
	command := exec.Command(qemuBinary(runtime.GOARCH), args...)
	if strings.TrimSpace(input.WorkingDir) != "" {
		command.Dir = input.WorkingDir
	}
	command.Env = os.Environ()
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if err := command.Start(); err != nil {
		return nil, err
	}
	machine := &execMachine{command: command, done: make(chan error, 1), qmpSocket: qmpSocket}
	go func() { machine.done <- command.Wait() }()
	return machine, nil
}

type execMachine struct {
	mu        sync.Mutex
	command   *exec.Cmd
	done      chan error
	waitErr   error
	waited    bool
	qmpSocket string
}

func (m *execMachine) PID() int {
	if m == nil || m.command == nil || m.command.Process == nil {
		return 0
	}
	return m.command.Process.Pid
}

func (m *execMachine) Alive() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.waited {
		return false
	}
	select {
	case err := <-m.done:
		m.waited, m.waitErr = true, err
		return false
	default:
		return true
	}
}

func (m *execMachine) Wait() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	if m.waited {
		err := m.waitErr
		m.mu.Unlock()
		return err
	}
	m.mu.Unlock()
	err := <-m.done
	m.mu.Lock()
	m.waited, m.waitErr = true, err
	m.mu.Unlock()
	return err
}

func (m *execMachine) ExitCode() *int {
	if m == nil || m.command == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.waited {
		select {
		case err := <-m.done:
			m.waited, m.waitErr = true, err
		default:
			return nil
		}
	}
	if m.command.ProcessState == nil {
		return nil
	}
	code := m.command.ProcessState.ExitCode()
	return &code
}

func (m *execMachine) Stop(ctx context.Context) error {
	if m == nil || !m.Alive() {
		return nil
	}
	if m.qmpSocket != "" && runtime.GOOS != "windows" {
		if qmpPowerdown(m.qmpSocket) == nil {
			return waitMachine(ctx, m)
		}
	}
	if err := m.command.Process.Signal(os.Interrupt); err != nil {
		_ = m.command.Process.Kill()
	}
	return waitMachine(ctx, m)
}

func waitMachine(ctx context.Context, machine *execMachine) error {
	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan error, 1)
	go func() { done <- machine.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		_ = machine.command.Process.Kill()
		return ctx.Err()
	}
}

func qemuArgs(input virtualizerprotocol.Request, arch string) ([]string, string, error) {
	memory := strings.TrimSpace(input.Memory)
	if memory == "" {
		memory = "1024M"
	}
	cpus := strings.TrimSpace(input.CPUs)
	if cpus == "" {
		cpus = "2"
	}
	args := []string{
		"-name", input.LoadID,
		"-machine", qemuMachineType(arch),
		"-m", memory,
		"-smp", cpus,
		"-display", "none",
		"-nographic",
		"-monitor", "none",
		"-serial", "mon:stdio",
	}
	args = append(args, qemuNetworkArgs(input)...)
	switch input.Graphics {
	case "virtio":
		args = append(args, "-vga", "virtio")
	case "vnc":
		display, err := qemuVNCDisplay(input.Endpoints)
		if err != nil {
			return nil, "", err
		}
		args = append(args, "-display", "vnc=127.0.0.1:"+strconv.Itoa(display), "-vga", "std")
	}
	qmpSocket := ""
	if strings.TrimSpace(input.WorkingDir) != "" {
		qmpSocket = filepath.Join(input.WorkingDir, "loads", "virtual-machines", normalizeLoadID(input.LoadID), "qmp.sock")
		args = append(args, "-qmp", "unix:"+qmpSocket+",server=on,wait=off")
	}
	if path := strings.TrimSpace(input.GuestEnrollmentPath); path != "" {
		args = append(args, "-fw_cfg", "name=opt/xallet/guest-enrollment,file="+path)
	}
	switch {
	case strings.TrimSpace(input.DiskPath) != "":
		args = append(args, "-drive", "file="+input.DiskPath+",format=qcow2,if=virtio")
	case strings.TrimSpace(input.Image) != "":
		args = append(args, "-snapshot", "-drive", "file="+input.Image+",format=raw,if=virtio,readonly=on")
	default:
		return nil, "", errors.New("virtual machine requires an image or disk")
	}
	return args, qmpSocket, nil
}

func qemuMachineType(arch string) string {
	if arch == "arm64" {
		return "virt"
	}
	return "pc"
}

func qemuBinary(arch string) string { return "qemu-system-" + normalizeArchitecture(arch) }

func normalizeArchitecture(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "x86_64", "x86-64", "amd64":
		return "x86_64"
	case "aarch64", "arm64":
		return "aarch64"
	default:
		if strings.TrimSpace(arch) == "" {
			return runtime.GOARCH
		}
		return strings.TrimSpace(arch)
	}
}

func normalizeLoadID(value string) string {
	cleaned := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "..", "_").Replace(strings.TrimSpace(value))
	if cleaned == "" {
		return "load"
	}
	return cleaned
}

func qemuNetworkArgs(input virtualizerprotocol.Request) []string {
	forwarded := make([]string, 0, len(input.Endpoints))
	for name, endpoint := range input.Endpoints {
		if input.Graphics == "vnc" && name == "vnc" {
			continue
		}
		guestPort, hostPort := endpoint.Target, endpoint.Published
		if hostPort == 0 {
			hostPort = guestPort
		}
		if guestPort > 0 && hostPort > 0 {
			forwarded = append(forwarded, fmt.Sprintf("hostfwd=tcp:127.0.0.1:%d-:%d", hostPort, guestPort))
		}
	}
	netdev := "user,id=net0"
	if len(forwarded) > 0 {
		netdev += "," + strings.Join(forwarded, ",")
	}
	return []string{"-netdev", netdev, "-device", "virtio-net-pci,netdev=net0"}
}

func qemuVNCDisplay(endpoints map[string]virtualizerprotocol.Endpoint) (int, error) {
	endpoint, ok := endpoints["vnc"]
	if !ok || endpoint.Published == 0 {
		return 0, nil
	}
	if endpoint.Published < 5900 {
		return 0, fmt.Errorf("QEMU VNC endpoint port %d must be at least 5900", endpoint.Published)
	}
	return endpoint.Published - 5900, nil
}

func qmpPowerdown(socketPath string) error {
	connection, err := net.DialTimeout("unix", socketPath, 2*time.Second)
	if err != nil {
		return err
	}
	defer connection.Close()
	if err := connection.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	reader := bufio.NewReader(connection)
	if _, err := reader.ReadString('\n'); err != nil {
		return err
	}
	for _, command := range []string{`{"execute":"qmp_capabilities"}`, `{"execute":"system_powerdown"}`} {
		if _, err := connection.Write([]byte(command + "\n")); err != nil {
			return err
		}
		if _, err := reader.ReadString('\n'); err != nil {
			return err
		}
	}
	return nil
}

func (h Handler) executeDisk(ctx context.Context, base virtualizerprotocol.Response, input virtualizerprotocol.Request) (virtualizerprotocol.Response, error) {
	if strings.TrimSpace(input.DiskPath) == "" {
		return base, errors.New("disk path is required")
	}
	diskPath := filepath.Clean(strings.TrimSpace(input.DiskPath))
	if diskPath == "." || diskPath == string(filepath.Separator) {
		return base, errors.New("disk path must identify a file")
	}
	directory := filepath.Dir(diskPath)
	switch input.Operation {
	case virtualizerprotocol.OperationDiskCreate:
		if strings.TrimSpace(input.DiskSize) == "" {
			return base, errors.New("disk size is required")
		}
		if _, err := os.Stat(diskPath); err == nil {
			base.Message = "virtualizer disk already exists"
			base.Accepted, base.Completed = true, true
			return base, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return base, err
		}
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return base, err
		}
		format := strings.ToLower(strings.TrimSpace(input.DiskFormat))
		if format != "qcow2" && format != "raw" {
			return base, fmt.Errorf("unsupported virtualizer disk format %q", input.DiskFormat)
		}
		if _, err := h.config.Runner.Run(ctx, directory, "qemu-img", "create", "-f", format, diskPath, input.DiskSize); err != nil {
			return base, err
		}
		base.Accepted, base.Completed, base.Created = true, true, true
		base.Message = "virtualizer disk created"
		return base, nil
	case virtualizerprotocol.OperationDiskDelete:
		if err := os.Remove(diskPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return base, err
		}
		base.Accepted, base.Completed = true, true
		base.Message = "virtualizer disk deleted"
		return base, nil
	case virtualizerprotocol.OperationDiskInfo:
		output, err := h.config.Runner.Run(ctx, directory, "qemu-img", "info", "--output=json", diskPath)
		if err != nil {
			return base, err
		}
		var info struct {
			ActualSize int64 `json:"actual-size"`
		}
		if err := json.Unmarshal(output, &info); err != nil {
			return base, err
		}
		base.Accepted, base.Completed, base.UsageAvailable = true, true, true
		base.UsageBytes = info.ActualSize
		base.Message = "virtualizer disk inspected"
		return base, nil
	case virtualizerprotocol.OperationDiskResize:
		if strings.TrimSpace(input.DiskSize) == "" {
			return base, errors.New("resize size is required")
		}
		if _, err := h.config.Runner.Run(ctx, directory, "qemu-img", "resize", diskPath, input.DiskSize); err != nil {
			return base, err
		}
		base.Accepted, base.Completed = true, true
		base.Message = "virtualizer disk resized"
		return base, nil
	case virtualizerprotocol.OperationSnapshotCreate:
		if strings.TrimSpace(input.SnapshotName) == "" {
			return base, errors.New("snapshot name is required")
		}
		if _, err := h.config.Runner.Run(ctx, directory, "qemu-img", "snapshot", "-c", input.SnapshotName, diskPath); err != nil {
			return base, err
		}
		if input.Retention > 0 {
			names, err := h.listSnapshots(ctx, directory, diskPath)
			if err != nil {
				return base, err
			}
			if len(names) > input.Retention {
				for _, name := range names[:len(names)-input.Retention] {
					if name == input.SnapshotName {
						continue
					}
					_, _ = h.config.Runner.Run(ctx, directory, "qemu-img", "snapshot", "-d", name, diskPath)
				}
			}
		}
		base.Accepted, base.Completed = true, true
		base.Message = "virtualizer snapshot created"
		return base, nil
	case virtualizerprotocol.OperationSnapshotList:
		names, err := h.listSnapshots(ctx, directory, diskPath)
		if err != nil {
			return base, err
		}
		base.Accepted, base.Completed = true, true
		base.Snapshots = names
		base.Message = "virtualizer snapshots listed"
		return base, nil
	case virtualizerprotocol.OperationSnapshotRestore:
		if strings.TrimSpace(input.SnapshotName) == "" {
			return base, errors.New("snapshot name is required")
		}
		if _, err := h.config.Runner.Run(ctx, directory, "qemu-img", "snapshot", "-a", input.SnapshotName, diskPath); err != nil {
			return base, err
		}
		base.Accepted, base.Completed = true, true
		base.Message = "virtualizer snapshot restored"
		return base, nil
	default:
		return base, errors.New("unsupported virtualizer disk operation")
	}
}

func (h Handler) listSnapshots(ctx context.Context, directory, disk string) ([]string, error) {
	output, err := h.config.Runner.Run(ctx, directory, "qemu-img", "snapshot", "-l", disk)
	if err != nil {
		return nil, err
	}
	return parseSnapshotNames(string(output)), nil
}

func parseSnapshotNames(output string) []string {
	var names []string
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Snapshot list:") || strings.HasPrefix(line, "ID ") || strings.HasPrefix(line, "tag name") || strings.HasPrefix(line, "qemu-img version") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !isDecimal(fields[0]) {
			continue
		}
		names = append(names, fields[1])
	}
	return names
}

func isDecimal(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func requestID(request pluginprotocol.Request) string {
	if strings.TrimSpace(request.RequestID) != "" {
		return request.RequestID
	}
	return "virtualizer-organizer"
}
