//go:build darwin && cgo

package runtime

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	vz "github.com/Code-Hex/vz"
)

// VZManager is the in-process Apple Virtualization.framework adapter. It boots
// Linux guests through a VZVirtualMachineConfiguration over the same
// VirtualMachine contract used by the QEMU adapter. Building this adapter
// requires darwin + cgo; running it requires the com.apple.security.virtualization
// entitlement and a macOS host that supports hardware virtualization.
type VZManager struct{}

var _ VirtualMachineManager = (*VZManager)(nil)

func NewVZManager() *VZManager { return &VZManager{} }

// newVZVirtualMachineAdapter is the build-tagged variant hooked into the VM
// adapter registry on hosts where the Virtualization binding is compiled.
func newVZVirtualMachineAdapter() (VirtualMachineManager, bool) {
	return NewVZManager(), true
}

func (m *VZManager) Hypervisor() VMHypervisor { return HypervisorVirtualization }

// Available reports whether the host can construct a virtual machine. The final
// entitlement/boot checks happen in Start, since the framework only validates a
// configuration at machine creation time.
func (m *VZManager) Available() bool { return true }

func (m *VZManager) Start(ctx context.Context, spec VMSpec, stdout, stderr io.Writer) (VirtualMachine, error) {
	config, err := vzConfigurationFor(spec, stdout, stderr)
	if err != nil {
		return nil, err
	}
	if valid, err := config.Validate(); err != nil {
		return nil, fmt.Errorf("vz configuration: %w", err)
	} else if !valid {
		return nil, fmt.Errorf("vz configuration did not validate")
	}
	machine := vz.NewVirtualMachine(config)
	startErr := make(chan error, 1)
	var started bool
	go func() {
		machine.Start(func(err error) {
			if err == nil {
				started = true
			}
			startErr <- err
		})
	}()
	select {
	case err := <-startErr:
		if err != nil {
			return nil, fmt.Errorf("vz start: %w", err)
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	_ = started
	return &vzVirtualMachine{machine: machine}, nil
}

// vzConfigurationFor builds a virtualization configuration from a VMSpec. The
// Linux kernel, initrd, and kernel command line are supplied through the
// workload environment (VZ_KERNEL, VZ_INITRD, VZ_CMDLINE) because the vz
// adapter boots a kernel, not a whole appliance disk. The declared raw image or
// per-workload disk is attached as a virtio block device.
func vzConfigurationFor(spec VMSpec, stdout, stderr io.Writer) (*vz.VirtualMachineConfiguration, error) {
	kernel := strings.TrimSpace(spec.Environment["VZ_KERNEL"])
	if _, err := os.Stat(kernel); err != nil {
		return nil, fmt.Errorf("vz requires VZ_KERNEL to point at a vmlinuz: %w", err)
	}
	var initrd string
	if path := strings.TrimSpace(spec.Environment["VZ_INITRD"]); path != "" {
		if _, err := os.Stat(path); err == nil {
			initrd = path
		}
	}
	cmdline := strings.TrimSpace(spec.Environment["VZ_CMDLINE"])
	if cmdline == "" {
		cmdline = "console=hvc0"
	}

	bootOptions := make([]vz.LinuxBootLoaderOption, 0, 2)
	if initrd != "" {
		bootOptions = append(bootOptions, vz.WithInitrd(initrd))
	}
	if cmdline != "" {
		bootOptions = append(bootOptions, vz.WithCommandLine(cmdline))
	}
	bootLoader := vz.NewLinuxBootLoader(kernel, bootOptions...)

	cpu := uint(2)
	if parsed, err := strconv.ParseUint(strings.TrimSpace(spec.Cpus), 10, 32); err == nil && parsed > 0 {
		cpu = uint(parsed)
	}
	memory, err := parseVZMemoryBytes(spec.Memory)
	if err != nil {
		return nil, err
	}

	config := vz.NewVirtualMachineConfiguration(bootLoader, cpu, memory)

	config.SetEntropyDevicesVirtualMachineConfiguration([]*vz.VirtioEntropyDeviceConfiguration{
		vz.NewVirtioEntropyDeviceConfiguration(),
	})
	config.SetMemoryBalloonDevicesVirtualMachineConfiguration([]vz.MemoryBalloonDeviceConfiguration{
		vz.NewVirtioTraditionalMemoryBalloonDeviceConfiguration(),
	})
	config.SetNetworkDevicesVirtualMachineConfiguration([]*vz.VirtioNetworkDeviceConfiguration{
		vz.NewVirtioNetworkDeviceConfiguration(vz.NewNATNetworkDeviceAttachment()),
	})

	readWrite, readOnly, err := vzDiskAttachment(spec)
	if err != nil {
		return nil, err
	}
	devices := make([]vz.StorageDeviceConfiguration, 0, 1)
	if readWrite != nil {
		devices = append(devices, vz.NewVirtioBlockDeviceConfiguration(readWrite))
	}
	if readOnly != nil {
		devices = append(devices, vz.NewVirtioBlockDeviceConfiguration(readOnly))
	}
	if len(devices) > 0 {
		config.SetStorageDevicesVirtualMachineConfiguration(devices)
	}

	serial := vz.NewFileHandleSerialPortAttachment(os.Stdin, os.Stdout)
	if _pipe, _err := vzConsolePipes(stdout, stderr); _err == nil {
		serial = vz.NewFileHandleSerialPortAttachment(_pipe.read, _pipe.write)
	}
	config.SetSerialPortsVirtualMachineConfiguration([]*vz.VirtioConsoleDeviceSerialPortConfiguration{
		vz.NewVirtioConsoleDeviceSerialPortConfiguration(serial),
	})

	return config, nil
}

type consolePipe struct {
	read  *os.File
	write *os.File
}

// vzConsolePipes builds an os.Pipe pair whose write end forwards guest serial
// output to the provided writers, so vz console output reaches the same log
// store as QEMU output. read is handed to the guest; a copy tail streams to the
// writers.
func vzConsolePipes(stdout, stderr io.Writer) (consolePipe, error) {
	read, write, err := os.Pipe()
	if err != nil {
		return consolePipe{}, err
	}
	if stdout != nil {
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := read.Read(buf)
				if n > 0 {
					_, _ = stdout.Write(buf[:n])
				}
				if err != nil {
					return
				}
			}
		}()
	}
	return consolePipe{read: read, write: write}, nil
}

// vzDiskAttachment resolves the raw disk image(s) for the guest. vz only
// supports raw disk images, so a declared per-workload disk must be raw; the
// base image, when raw, is attached read-only.
func vzDiskAttachment(spec VMSpec) (_write, _readOnly vz.StorageDeviceAttachment, err error) {
	if spec.Disk != "" {
		attachment, attachErr := vz.NewDiskImageStorageDeviceAttachment(spec.Disk, false)
		if attachErr != nil {
			return nil, nil, fmt.Errorf("vz disk attachment: %w", attachErr)
		}
		return attachment, nil, nil
	}
	if spec.Image != "" {
		attachment, attachErr := vz.NewDiskImageStorageDeviceAttachment(spec.Image, true)
		if attachErr != nil {
			return nil, nil, fmt.Errorf("vz image attachment: %w", attachErr)
		}
		return nil, attachment, nil
	}
	return nil, nil, fmt.Errorf("virtual machine requires an image or disk")
}

// parseVZMemoryBytes converts a memory string like "4G" or "2048M" to bytes.
// vz expects the size in bytes. Defaults to 1 GiB.
func parseVZMemoryBytes(value string) (uint64, error) {
	memory := strings.TrimSpace(value)
	if memory == "" {
		return 1 << 30, nil
	}
	multiplier := uint64(1)
	for _, suffix := range []struct {
		text string
		mult uint64
	}{
		{"G", 1 << 30}, {"GiB", 1 << 30},
		{"M", 1 << 20}, {"MiB", 1 << 20},
		{"K", 1 << 10}, {"KiB", 1 << 10},
	} {
		if strings.HasSuffix(memory, suffix.text) {
			multiplier = suffix.mult
			memory = strings.TrimSuffix(memory, suffix.text)
			break
		}
	}
	parsed, err := strconv.ParseUint(strings.TrimSpace(memory), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid vz memory %q: %w", value, err)
	}
	return parsed * multiplier, nil
}

// vzVirtualMachine adapts a vz.VirtualMachine to the supervised contract.
type vzVirtualMachine struct {
	machine *vz.VirtualMachine
}

func (m *vzVirtualMachine) PID() int {
	// The framework owns the guest as a user-space process, not a child we can
	// reattach after a restart, so there is no stable pid.
	return 0
}

func (m *vzVirtualMachine) Identity() string { return "vz" }

func (m *vzVirtualMachine) Alive() bool {
	switch m.machine.State() {
	case vz.VirtualMachineStateRunning, vz.VirtualMachineStateStarting, vz.VirtualMachineStateResuming, vz.VirtualMachineStatePaused:
		return true
	default:
		return false
	}
}

func (m *vzVirtualMachine) Wait() error {
	for state := range m.machine.StateChangedNotify() {
		switch state {
		case vz.VirtualMachineStateStopped, vz.VirtualMachineStateError:
			return nil
		}
	}
	return nil
}

func (m *vzVirtualMachine) Stop(ctx context.Context, timeout time.Duration) error {
	if !m.machine.CanRequestStop() {
		return fmt.Errorf("vz guest cannot be requested to stop")
	}
	if _, err := m.machine.RequestStop(); err != nil {
		return fmt.Errorf("vz request stop: %w", err)
	}
	return nil
}
