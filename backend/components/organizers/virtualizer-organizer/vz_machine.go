//go:build darwin && cgo

package virtualizerorganizer

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	vz "github.com/Code-Hex/vz"
	virtualizerprotocol "github.com/akive/xallet/backend/protocol/virtualizer"
)

func startVZMachine(ctx context.Context, input virtualizerprotocol.Request) (RunningMachine, error) {
	config, err := vzConfigurationFor(input)
	if err != nil {
		return nil, err
	}
	if valid, err := config.Validate(); err != nil {
		return nil, fmt.Errorf("vz configuration: %w", err)
	} else if !valid {
		return nil, fmt.Errorf("vz configuration did not validate")
	}
	machine := vz.NewVirtualMachine(config)
	started := make(chan error, 1)
	go func() { machine.Start(func(err error) { started <- err }) }()
	select {
	case err := <-started:
		if err != nil {
			return nil, fmt.Errorf("vz start: %w", err)
		}
		return &vzRunningMachine{machine: machine}, nil
	case <-ctx.Done():
		_, _ = machine.RequestStop()
		return nil, ctx.Err()
	}
}

func vzConfigurationFor(input virtualizerprotocol.Request) (*vz.VirtualMachineConfiguration, error) {
	kernel := strings.TrimSpace(os.Getenv("VZ_KERNEL"))
	if _, err := os.Stat(kernel); err != nil {
		return nil, fmt.Errorf("vz requires VZ_KERNEL to point at a vmlinuz: %w", err)
	}
	initrd := strings.TrimSpace(os.Getenv("VZ_INITRD"))
	if _, err := os.Stat(initrd); err != nil {
		initrd = ""
	}
	cmdline := strings.TrimSpace(os.Getenv("VZ_CMDLINE"))
	if cmdline == "" {
		cmdline = "console=hvc0"
	}
	bootOptions := make([]vz.LinuxBootLoaderOption, 0, 2)
	if initrd != "" {
		bootOptions = append(bootOptions, vz.WithInitrd(initrd))
	}
	bootOptions = append(bootOptions, vz.WithCommandLine(cmdline))
	bootLoader := vz.NewLinuxBootLoader(kernel, bootOptions...)
	cpu := uint(2)
	if parsed, err := strconv.ParseUint(strings.TrimSpace(input.CPUs), 10, 32); err == nil && parsed > 0 {
		cpu = uint(parsed)
	}
	memory, err := parseVZMemoryBytes(input.Memory)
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
	readWrite, readOnly, err := vzDiskAttachment(input)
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
	serialRead, serialWrite, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("vz console pipe: %w", err)
	}
	go func() {
		_, _ = io.Copy(io.Discard, serialRead)
		_ = serialRead.Close()
	}()
	serial := vz.NewFileHandleSerialPortAttachment(serialRead, serialWrite)
	config.SetSerialPortsVirtualMachineConfiguration([]*vz.VirtioConsoleDeviceSerialPortConfiguration{
		vz.NewVirtioConsoleDeviceSerialPortConfiguration(serial),
	})
	return config, nil
}

func vzDiskAttachment(input virtualizerprotocol.Request) (vz.StorageDeviceAttachment, vz.StorageDeviceAttachment, error) {
	if disk := strings.TrimSpace(input.DiskPath); disk != "" {
		attachment, err := vz.NewDiskImageStorageDeviceAttachment(disk, false)
		if err != nil {
			return nil, nil, fmt.Errorf("vz disk attachment: %w", err)
		}
		return attachment, nil, nil
	}
	if image := strings.TrimSpace(input.Image); image != "" {
		attachment, err := vz.NewDiskImageStorageDeviceAttachment(image, true)
		if err != nil {
			return nil, nil, fmt.Errorf("vz image attachment: %w", err)
		}
		return nil, attachment, nil
	}
	return nil, nil, fmt.Errorf("virtual machine requires an image or disk")
}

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
		{"G", 1 << 30}, {"GiB", 1 << 30}, {"M", 1 << 20}, {"MiB", 1 << 20}, {"K", 1 << 10}, {"KiB", 1 << 10},
	} {
		if strings.HasSuffix(memory, suffix.text) {
			multiplier, memory = suffix.mult, strings.TrimSuffix(memory, suffix.text)
			break
		}
	}
	parsed, err := strconv.ParseUint(strings.TrimSpace(memory), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid vz memory %q: %w", value, err)
	}
	return parsed * multiplier, nil
}

type vzRunningMachine struct{ machine *vz.VirtualMachine }

func (m *vzRunningMachine) PID() int { return 0 }
func (m *vzRunningMachine) Alive() bool {
	switch m.machine.State() {
	case vz.VirtualMachineStateRunning, vz.VirtualMachineStateStarting, vz.VirtualMachineStateResuming, vz.VirtualMachineStatePaused:
		return true
	default:
		return false
	}
}
func (m *vzRunningMachine) Stop(context.Context) error {
	if !m.machine.CanRequestStop() {
		return fmt.Errorf("vz guest cannot be requested to stop")
	}
	if _, err := m.machine.RequestStop(); err != nil {
		return fmt.Errorf("vz request stop: %w", err)
	}
	return nil
}
func (m *vzRunningMachine) Wait() error {
	for state := range m.machine.StateChangedNotify() {
		if state == vz.VirtualMachineStateStopped || state == vz.VirtualMachineStateError {
			return nil
		}
	}
	return nil
}
func (m *vzRunningMachine) ExitCode() *int { return nil }
