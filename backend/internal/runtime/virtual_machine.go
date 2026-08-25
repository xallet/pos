package runtime

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var ErrHypervisorUnavailable = errors.New("no adapter available for the requested hypervisor")

// QEMUGuestEnrollmentFirmwarePath is the Linux fw_cfg sysfs file exposed by
// qemu's opt/xallet/guest-enrollment entry. A guest xalletd reads it only when
// an explicit environment override was not supplied.
const QEMUGuestEnrollmentFirmwarePath = "/sys/firmware/qemu_fw_cfg/by_name/opt/xallet/guest-enrollment/raw"

type VMSpec struct {
	LoadID      string
	Image       string
	Disk        string
	Hypervisor  VMHypervisor
	Graphics    string
	Cpus        string
	Memory      string
	Environment map[string]string
	Directory   string
	// GuestEnrollmentPath is a host-only file containing a one-time guest
	// bootstrap. QEMU exposes it through fw_cfg; the secret itself never enters
	// the VM command line, environment, or persisted Load state.
	GuestEnrollmentPath string
	TimeoutSeconds      int
	Endpoints           map[string]EndpointSpec
}

// VirtualMachine is the supervised VM handle, mirroring ManagedProcess for
// processes. Hypervisor adapters return one after a successful start.
type VirtualMachine interface {
	PID() int
	Identity() string
	Alive() bool
	Wait() error
	Stop(context.Context, time.Duration) error
}

// VirtualMachineCommandMetadata is optional diagnostic metadata for an
// in-process development adapter. Package-backed machines intentionally do
// not implement it, so native command arguments never return to the kernel.
type VirtualMachineCommandMetadata interface {
	CommandLine() []string
}

// VirtualMachinePackageMetadata identifies a machine owned by a selected
// Organizer Package. The Package identity and provider machine identity are
// safe lifecycle metadata; native process handles remain inside the Package.
type VirtualMachinePackageMetadata interface {
	PackageID() string
	MachineID() string
}

// VirtualMachineRecovery is an optional recovery seam for Package-backed
// machines. Recovery is addressed by the Package-owned machine identity, not
// by asking xalletd to inspect or reattach a native host process.
type VirtualMachineRecovery interface {
	Recover(context.Context, string, string) (VirtualMachine, error)
}

// VirtualMachineManagerPackageMetadata identifies the Package that owns a
// manager. It prevents a recovered machine from being routed to a different
// Package that happens to provide the same hypervisor capability.
type VirtualMachineManagerPackageMetadata interface {
	PackageID() string
}

// VirtualMachineManager is a hypervisor adapter. It starts, detects, and stops
// VMs for a specific hypervisor. There is one adapter per hypervisor so that a
// missing capability fails with an explicit message instead of silently
// approximating unsupported isolation behavior.
type VirtualMachineManager interface {
	// Hypervisor reports which hypervisor this adapter supervises.
	Hypervisor() VMHypervisor
	// Available reports whether the current host can provide this hypervisor.
	Available() bool
	// Start boots a VM from the spec, streaming stdout/stderr to the writers.
	Start(ctx context.Context, spec VMSpec, stdout, stderr io.Writer) (VirtualMachine, error)
}

// qemuVirtualMachine adapts a QEMU guest to VirtualMachine. QEMU guests are
// supervised as managed processes, reusing cross-platform identity, liveness,
// and graceful process-group stop logic. When a QMP monitor socket is enabled,
// Stop first asks the guest to power down so it can flush, then falls back to
// the managed-process stop path.
type qemuVirtualMachine struct {
	inner     ManagedProcess
	qmpSocket string
	command   []string
}

func (m *qemuVirtualMachine) CommandLine() []string { return append([]string(nil), m.command...) }

func (m *qemuVirtualMachine) PID() int { return m.inner.PID() }
func (m *qemuVirtualMachine) Identity() string {
	return m.inner.Identity()
}
func (m *qemuVirtualMachine) Alive() bool { return m.inner.Alive() }
func (m *qemuVirtualMachine) Wait() error {
	return m.inner.Wait()
}
func (m *qemuVirtualMachine) Stop(ctx context.Context, timeout time.Duration) error {
	if m.qmpSocket != "" && m.inner.Alive() {
		if qmpPowerdown(m.qmpSocket) == nil {
			waitCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			if err := m.waitForExit(waitCtx); err == nil {
				return nil
			}
		}
	}
	return m.inner.Stop(ctx, timeout)
}

func (m *qemuVirtualMachine) waitForExit(ctx context.Context) error {
	done := make(chan error, 1)
	go func() { done <- m.inner.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// qmpPowerdown sends a graceful system_powerdown over the QEMU QMP monitor,
// which asks the guest OS to shut down and lets QEMU exit on its own.
func qmpPowerdown(socketPath string) error {
	conn, err := net.DialTimeout("unix", socketPath, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	reader := bufio.NewReader(conn)
	// The server greets first, then requires a qmp_capabilities handshake.
	if _, err := reader.ReadString('\n'); err != nil {
		return fmt.Errorf("qmp greeting: %w", err)
	}
	if _, err := conn.Write([]byte(`{"execute":"qmp_capabilities"}` + "\n")); err != nil {
		return err
	}
	if _, err := reader.ReadString('\n'); err != nil {
		return fmt.Errorf("qmp capabilities: %w", err)
	}
	if _, err := conn.Write([]byte(`{"execute":"system_powerdown"}` + "\n")); err != nil {
		return err
	}
	if _, err := reader.ReadString('\n'); err != nil {
		return fmt.Errorf("qmp powerdown: %w", err)
	}
	return nil
}

type QEMUManager struct {
	processes ProcessManager
}

func NewQEMUManager(processes ProcessManager) *QEMUManager {
	if processes == nil {
		processes = ExecProcessManager{}
	}
	return &QEMUManager{processes: processes}
}

func (m *QEMUManager) Hypervisor() VMHypervisor { return HypervisorQEMU }

func (m *QEMUManager) Available() bool {
	_, err := exec.LookPath(qemuSystemBinary(runtime.GOARCH))
	return err == nil
}

func (m *QEMUManager) Start(ctx context.Context, spec VMSpec, stdout, stderr io.Writer) (VirtualMachine, error) {
	args, err := qemuRuntimeArgs(spec, runtime.GOARCH)
	if err != nil {
		return nil, err
	}
	process, err := m.processes.Start(ManagedProcessSpec{
		Directory:   spec.Directory,
		Command:     qemuSystemBinary(runtime.GOARCH),
		Args:        args,
		Environment: cloneStringMap(spec.Environment),
		Stdout:      stdout,
		Stderr:      stderr,
	})
	if err != nil {
		return nil, err
	}
	return &qemuVirtualMachine{
		inner:     process,
		qmpSocket: qemuQMPSocket(spec.Directory),
		command:   append([]string{qemuSystemBinary(runtime.GOARCH)}, args...),
	}, nil
}

// qemuQMPSocket is the QMP monitor socket path used for graceful powerdown. It
// is only enabled when the runtime directory is set, mirroring qemuRuntimeArgs.
func qemuQMPSocket(dir string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "qmp.sock")
}

// qemuRuntimeArgs builds the supervised QEMU argument vector. The guest boots
// a per-load qcow2 disk, or directly from the base image in snapshot mode
// when no disk is declared. Graphics map to headless, VNC, virtio output, or
// guest-provided RDP through a declared host-forwarded endpoint.
func qemuRuntimeArgs(spec VMSpec, arch string) ([]string, error) {
	memory := strings.TrimSpace(spec.Memory)
	if memory == "" {
		memory = "1024M"
	}
	cpus := strings.TrimSpace(spec.Cpus)
	if cpus == "" {
		cpus = "2"
	}

	args := []string{
		"-name", spec.LoadID,
		"-machine", qemuMachineType(normalizeArchitecture(arch)),
		"-m", memory,
		"-smp", cpus,
		"-display", "none",
		"-nographic",
		"-monitor", "none",
		"-serial", "mon:stdio",
	}

	args = append(args, qemuNetArgs(spec)...)

	switch spec.Graphics {
	case "virtio":
		args = append(args, "-vga", "virtio")
	case "vnc":
		vncDisplay, err := qemuVNCDisplay(spec.Endpoints)
		if err != nil {
			return nil, err
		}
		args = append(args, "-display", "vnc=127.0.0.1:"+strconv.Itoa(vncDisplay), "-vga", "std")
	}

	if dir := spec.Directory; dir != "" {
		args = append(args, "-qmp", "unix:"+qemuQMPSocket(dir)+",server=on,wait=off")
	}
	if path := strings.TrimSpace(spec.GuestEnrollmentPath); path != "" {
		args = append(args, "-fw_cfg", "name=opt/xallet/guest-enrollment,file="+path)
	}

	switch {
	case spec.Disk != "":
		args = append(args, "-drive", fmt.Sprintf("file=%s,format=qcow2,if=virtio", spec.Disk))
	case spec.Image != "":
		args = append(args, "-snapshot")
		args = append(args, "-drive", fmt.Sprintf("file=%s,format=raw,if=virtio,readonly=on", spec.Image))
	default:
		return nil, errors.New("virtual machine requires an image or disk")
	}
	return args, nil
}

// qemuVNCDisplay converts Xallet's concrete host VNC port to QEMU's VNC
// display number, where display 0 is TCP 5900. Leaving the endpoint absent
// preserves the conventional :0 default for a directly constructed VMSpec.
func qemuVNCDisplay(endpoints map[string]EndpointSpec) (int, error) {
	port, ok := vmDisplayPort(endpoints, "vnc")
	if !ok {
		return 0, nil
	}
	if port < 5900 {
		return 0, fmt.Errorf("QEMU VNC endpoint port %d must be at least 5900", port)
	}
	return port - 5900, nil
}

func qemuMachineType(arch string) string {
	if arch == "arm64" {
		return "virt"
	}
	return "pc"
}

// qemuNetArgs builds a user-mode network with host forwarding for each declared
// endpoint so published ports are reachable on the host loopback. This is what
// makes guest health probes and host ingress possible.
func qemuNetArgs(spec VMSpec) []string {
	hostForwards := make([]string, 0, len(spec.Endpoints))
	for name, endpoint := range spec.Endpoints {
		// QEMU's VNC server binds the host port directly. It is not a guest
		// network service, so adding a user-network forward would attempt to
		// claim the same port a second time.
		if spec.Graphics == "vnc" && name == "vnc" {
			continue
		}
		guestPort := endpoint.Target
		hostPort := endpoint.Published
		if hostPort == 0 {
			hostPort = guestPort
		}
		if hostPort <= 0 || guestPort <= 0 {
			continue
		}
		hostForwards = append(hostForwards,
			fmt.Sprintf("hostfwd=tcp:127.0.0.1:%d-:%d", hostPort, guestPort))
	}
	netdev := "user,id=net0"
	if len(hostForwards) > 0 {
		netdev += "," + strings.Join(hostForwards, ",")
	}
	return []string{
		"-netdev", netdev,
		"-device", "virtio-net-pci,netdev=net0",
	}
}

func qemuSystemBinary(arch string) string {
	return "qemu-system-" + normalizeArchitecture(arch)
}

// qemuRuntimeDir returns the per-load runtime directory that hosts the
// guest disk and any side artifacts.
func qemuRuntimeDir(root, loadID string) string {
	path := filepath.Join(root, "loads", "virtual-machines", normalizeLoadID(loadID))
	return path
}

func normalizeLoadID(id string) string {
	cleaned := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "..", "_").Replace(id)
	if cleaned == "" {
		return "load"
	}
	return cleaned
}
