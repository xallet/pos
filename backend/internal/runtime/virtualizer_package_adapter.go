package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	virtualizerprotocol "github.com/akive/xallet/backend/protocol/virtualizer"
)

// VirtualizerActionAdapter is the narrow host seam for a selected virtualizer
// Organizer Package. It carries typed lifecycle intent across the Package
// boundary and does not expose native command output to the kernel.
type VirtualizerActionAdapter interface {
	Deploy(context.Context, Manifest, *Driver) (pluginprotocol.Result, error)
	Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error)
}

// VirtualizerDiskAdapter is the host seam for disk mechanics used by local
// virtual-machine loads. The kernel owns disk records and authorization; the
// selected Organizer Package owns qemu-img and host filesystem mechanics.
type VirtualizerDiskAdapter interface {
	CreateDisk(context.Context, string, string, string) (bool, error)
	DeleteDisk(context.Context, string) error
	InspectDisk(context.Context, string) (int64, bool, error)
	ResizeDisk(context.Context, string, string) error
	CreateSnapshot(context.Context, string, string, int) error
	ListSnapshots(context.Context, string) ([]string, error)
	RestoreSnapshot(context.Context, string, string) error
}

// VirtualizerMachineProvider exposes supervised local guest lifecycle through
// the selected Virtualizer Organizer Package. The host kernel keeps only this
// typed handle; native QEMU or Virtualization.framework state stays in the
// Package process.
type VirtualizerMachineProvider interface {
	MachineManager(VMHypervisor) (VirtualMachineManager, bool)
}

type packageVirtualizerAdapter struct {
	plugin    PluginInvoker
	packageID string
}

func newPackageVirtualizerAdapter(plugin PluginInvoker, packageID string) VirtualizerActionAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	return &packageVirtualizerAdapter{plugin: plugin, packageID: packageID}
}

func (a *packageVirtualizerAdapter) Deploy(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return a.invoke(ctx, load, driver, virtualizerprotocol.OperationDeploy, pluginprotocol.OperationApply)
}

func (a *packageVirtualizerAdapter) Remove(ctx context.Context, load Manifest, driver *Driver) (pluginprotocol.Result, error) {
	return a.invoke(ctx, load, driver, virtualizerprotocol.OperationRemove, pluginprotocol.OperationRemove)
}

func (a *packageVirtualizerAdapter) CreateDisk(ctx context.Context, path, size, format string) (bool, error) {
	response, err := a.invokeDisk(ctx, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:disk:create:" + path,
		Operation: virtualizerprotocol.OperationDiskCreate, DiskPath: path, DiskSize: size, DiskFormat: format,
	}, pluginprotocol.OperationApply)
	return response.Created, err
}

func (a *packageVirtualizerAdapter) InspectDisk(ctx context.Context, path string) (int64, bool, error) {
	response, err := a.invokeDisk(ctx, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:disk:info:" + path,
		Operation: virtualizerprotocol.OperationDiskInfo, DiskPath: path,
	}, pluginprotocol.OperationObserve)
	return response.UsageBytes, response.UsageAvailable, err
}

func (a *packageVirtualizerAdapter) DeleteDisk(ctx context.Context, path string) error {
	_, err := a.invokeDisk(ctx, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:disk:delete:" + path,
		Operation: virtualizerprotocol.OperationDiskDelete, DiskPath: path,
	}, pluginprotocol.OperationApply)
	return err
}

func (a *packageVirtualizerAdapter) ResizeDisk(ctx context.Context, path, size string) error {
	_, err := a.invokeDisk(ctx, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:disk:resize:" + path,
		Operation: virtualizerprotocol.OperationDiskResize, DiskPath: path, DiskSize: size,
	}, pluginprotocol.OperationApply)
	return err
}

func (a *packageVirtualizerAdapter) CreateSnapshot(ctx context.Context, path, name string, retention int) error {
	_, err := a.invokeDisk(ctx, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:snapshot:create:" + path + ":" + name,
		Operation: virtualizerprotocol.OperationSnapshotCreate, DiskPath: path, SnapshotName: name, Retention: retention,
	}, pluginprotocol.OperationApply)
	return err
}

func (a *packageVirtualizerAdapter) ListSnapshots(ctx context.Context, path string) ([]string, error) {
	response, err := a.invokeDisk(ctx, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:snapshot:list:" + path,
		Operation: virtualizerprotocol.OperationSnapshotList, DiskPath: path,
	}, pluginprotocol.OperationObserve)
	return response.Snapshots, err
}

func (a *packageVirtualizerAdapter) RestoreSnapshot(ctx context.Context, path, name string) error {
	_, err := a.invokeDisk(ctx, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:snapshot:restore:" + path + ":" + name,
		Operation: virtualizerprotocol.OperationSnapshotRestore, DiskPath: path, SnapshotName: name,
	}, pluginprotocol.OperationApply)
	return err
}

func (a *packageVirtualizerAdapter) MachineManager(hypervisor VMHypervisor) (VirtualMachineManager, bool) {
	if a == nil || a.plugin == nil || (hypervisor != HypervisorQEMU && hypervisor != HypervisorVirtualization) {
		return nil, false
	}
	if hypervisor == HypervisorVirtualization && runtime.GOOS != "darwin" {
		return nil, false
	}
	return &packageVirtualMachineManager{adapter: a, hypervisor: hypervisor, packageID: a.packageID}, true
}

type packageVirtualMachineManager struct {
	adapter    *packageVirtualizerAdapter
	hypervisor VMHypervisor
	packageID  string
}

func (m *packageVirtualMachineManager) Hypervisor() VMHypervisor { return m.hypervisor }

func (m *packageVirtualMachineManager) PackageID() string {
	if m == nil {
		return ""
	}
	return m.packageID
}

func (m *packageVirtualMachineManager) Available() bool {
	return m != nil && m.adapter != nil && m.adapter.plugin != nil
}

func (m *packageVirtualMachineManager) Start(ctx context.Context, spec VMSpec, stdout, stderr io.Writer) (VirtualMachine, error) {
	if m == nil || m.adapter == nil {
		return nil, fmt.Errorf("virtualizer Organizer machine manager is not configured")
	}
	request := virtualizerprotocol.NewRequest("virtualizer:machine:start:"+spec.LoadID, virtualizerprotocol.OperationMachineStart)
	request.LoadID = spec.LoadID
	request.Hypervisor = string(spec.Hypervisor)
	request.Image = spec.Image
	request.DiskPath = spec.Disk
	request.Graphics = spec.Graphics
	request.CPUs = spec.Cpus
	request.Memory = spec.Memory
	request.WorkingDir = spec.Directory
	request.GuestEnrollmentPath = spec.GuestEnrollmentPath
	request.Endpoints = make(map[string]virtualizerprotocol.Endpoint, len(spec.Endpoints))
	for name, endpoint := range spec.Endpoints {
		request.Endpoints[name] = virtualizerprotocol.Endpoint{Target: endpoint.Target, Published: endpoint.Published}
	}
	response, err := m.adapter.invokeMachine(ctx, request, pluginprotocol.OperationApply)
	if err != nil {
		return nil, err
	}
	return &packageVirtualMachine{
		manager: m, loadID: spec.LoadID, machineID: firstNonEmpty(response.MachineID, spec.LoadID),
		pid: response.PID, alive: response.Alive || !response.Exited,
	}, nil
}

// Recover re-enters the Organizer Package by its durable machine identity.
// xalletd deliberately does not use the persisted PID or inspect the host
// process table for Package-owned guests.
func (m *packageVirtualMachineManager) Recover(ctx context.Context, loadID, machineID string) (VirtualMachine, error) {
	if m == nil || m.adapter == nil {
		return nil, fmt.Errorf("virtualizer Organizer machine manager is not configured")
	}
	loadID = strings.TrimSpace(loadID)
	machineID = strings.TrimSpace(machineID)
	if loadID == "" || machineID == "" {
		return nil, fmt.Errorf("virtualizer machine recovery requires load and machine identities")
	}
	response, err := m.status(ctx, loadID, machineID)
	if err != nil {
		return nil, err
	}
	return &packageVirtualMachine{
		manager: m, loadID: loadID, machineID: firstNonEmpty(response.MachineID, machineID),
		pid: response.PID, alive: response.Alive && !response.Exited, exitCode: response.ExitCode,
	}, nil
}

type packageVirtualMachine struct {
	manager   *packageVirtualMachineManager
	loadID    string
	machineID string
	pid       int
	mu        sync.Mutex
	alive     bool
	exitCode  *int
}

func (m *packageVirtualMachine) PID() int { return m.pid }

func (m *packageVirtualMachine) PackageID() string {
	if m == nil || m.manager == nil {
		return ""
	}
	return m.manager.packageID
}

func (m *packageVirtualMachine) MachineID() string {
	if m == nil {
		return ""
	}
	return m.machineID
}

func (m *packageVirtualMachine) Identity() string {
	if m == nil || strings.TrimSpace(m.machineID) == "" {
		return "virtualizer-package"
	}
	return m.machineID
}

func (m *packageVirtualMachine) Alive() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.alive
}

func (m *packageVirtualMachine) Wait() error {
	if m == nil {
		return nil
	}
	for m.Alive() {
		response, err := m.manager.status(context.Background(), m.loadID, m.machineID)
		if err != nil {
			return err
		}
		m.mu.Lock()
		m.alive, m.exitCode = response.Alive, response.ExitCode
		m.mu.Unlock()
		if !response.Alive {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.exitCode != nil && *m.exitCode != 0 {
		return fmt.Errorf("virtual machine exited with code %d", *m.exitCode)
	}
	return nil
}

func (m *packageVirtualMachine) Stop(ctx context.Context, timeout time.Duration) error {
	if m == nil || !m.Alive() {
		return nil
	}
	stopContext := ctx
	if stopContext == nil {
		stopContext = context.Background()
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		stopContext, cancel = context.WithTimeout(stopContext, timeout)
		defer cancel()
	}
	response, err := m.manager.adapter.invokeMachine(stopContext, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:machine:stop:" + m.loadID,
		Operation: virtualizerprotocol.OperationMachineStop, LoadID: m.loadID, MachineID: m.machineID,
	}, pluginprotocol.OperationRemove)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.alive, m.exitCode = false, response.ExitCode
	m.mu.Unlock()
	return nil
}

func (m *packageVirtualMachineManager) status(ctx context.Context, loadID, machineID string) (virtualizerprotocol.Response, error) {
	return m.adapter.invokeMachine(ctx, virtualizerprotocol.Request{
		Protocol: virtualizerprotocol.Version, RequestID: "virtualizer:machine:status:" + loadID,
		Operation: virtualizerprotocol.OperationMachineStatus, LoadID: loadID, MachineID: machineID,
	}, pluginprotocol.OperationObserve)
}

func (a *packageVirtualizerAdapter) invokeMachine(ctx context.Context, request virtualizerprotocol.Request, operation string) (virtualizerprotocol.Response, error) {
	if err := request.Validate(); err != nil {
		return virtualizerprotocol.Response{}, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return virtualizerprotocol.Response{}, fmt.Errorf("encode virtualizer machine request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation, Kind: pluginprotocol.KindOrganizer, PackageID: a.packageID,
		Load: Manifest{ID: request.RequestID}, Intent: payload,
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return virtualizerprotocol.Response{}, err
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return virtualizerprotocol.Response{}, err
	}
	if len(result.Payload) == 0 {
		return virtualizerprotocol.Response{}, fmt.Errorf("virtualizer Organizer Package returned an empty machine response")
	}
	var response virtualizerprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return virtualizerprotocol.Response{}, fmt.Errorf("decode virtualizer machine response: %w", err)
	}
	if response.Protocol != virtualizerprotocol.Version || response.RequestID != request.RequestID {
		return virtualizerprotocol.Response{}, fmt.Errorf("virtualizer machine response identity does not match request")
	}
	if !response.OK {
		return response, fmt.Errorf("virtualizer Organizer Package machine operation failed: %s", firstNonEmpty(response.Error, "operation failed"))
	}
	return response, nil
}

func (a *packageVirtualizerAdapter) invoke(ctx context.Context, load Manifest, driver *Driver, action virtualizerprotocol.Operation, pluginOperation string) (pluginprotocol.Result, error) {
	if driver == nil {
		driver = &Driver{}
	}
	request := virtualizerprotocol.NewRequest("virtualizer:"+load.ID+":"+string(action), action)
	request.Provider = driver.Provider
	request.Project = driver.Project
	request.Hypervisor = string(driver.Hypervisor)
	request.Image = driver.Image
	request.OneShot = isExternalVMHypervisor(driver.Hypervisor)
	request.Command = driver.Command
	request.Args = append([]string(nil), driver.Args...)
	request.RemoveCommand = driver.RemoveCommand
	request.RemoveArgs = append([]string(nil), driver.RemoveArgs...)
	request.WorkingDir = driver.CWD
	for key := range driver.Environment {
		request.EnvironmentKeys = append(request.EnvironmentKeys, key)
	}
	sort.Strings(request.EnvironmentKeys)
	if err := request.Validate(); err != nil {
		return pluginprotocol.Result{}, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return pluginprotocol.Result{}, fmt.Errorf("encode virtualizer Organizer request: %w", err)
	}
	invocation := PluginInvocation{
		Operation:         pluginOperation,
		Kind:              pluginprotocol.KindOrganizer,
		PackageID:         a.packageID,
		Load:              Manifest{ID: "virtualizer-organizer:" + request.RequestID},
		Driver:            &Driver{Provider: driver.Provider, Component: "virtualizer-organizer", CWD: driver.CWD},
		SecretEnvironment: cloneStringMap(driver.Environment),
		Intent:            payload,
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	if len(result.Payload) == 0 {
		return pluginprotocol.Result{}, fmt.Errorf("virtualizer Organizer Package returned an empty response")
	}
	var response virtualizerprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return pluginprotocol.Result{}, fmt.Errorf("decode virtualizer Organizer response: %w", err)
	}
	if response.Protocol != virtualizerprotocol.Version || response.RequestID != request.RequestID {
		return pluginprotocol.Result{}, fmt.Errorf("virtualizer Organizer response identity does not match request")
	}
	if !response.OK {
		return pluginprotocol.Result{}, fmt.Errorf("virtualizer Organizer Package failed: %s", firstNonEmpty(response.Error, "operation failed"))
	}
	status := "accepted"
	if response.Completed {
		status = "completed"
	}
	return pluginprotocol.Result{Status: status, Message: response.Message}, nil
}

func (a *packageVirtualizerAdapter) invokeDisk(ctx context.Context, request virtualizerprotocol.Request, operation string) (virtualizerprotocol.Response, error) {
	if err := request.Validate(); err != nil {
		return virtualizerprotocol.Response{}, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return virtualizerprotocol.Response{}, fmt.Errorf("encode virtualizer disk request: %w", err)
	}
	invocation := PluginInvocation{
		Operation: operation,
		Kind:      pluginprotocol.KindOrganizer,
		PackageID: a.packageID,
		Load:      Manifest{ID: request.RequestID},
		Intent:    payload,
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleOrganizer)
	if err != nil {
		return virtualizerprotocol.Response{}, err
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if err != nil {
		return virtualizerprotocol.Response{}, err
	}
	if len(result.Payload) == 0 {
		return virtualizerprotocol.Response{}, fmt.Errorf("virtualizer Organizer Package returned an empty disk response")
	}
	var response virtualizerprotocol.Response
	if err := json.Unmarshal(result.Payload, &response); err != nil {
		return virtualizerprotocol.Response{}, fmt.Errorf("decode virtualizer disk response: %w", err)
	}
	if response.Protocol != virtualizerprotocol.Version || response.RequestID != request.RequestID {
		return virtualizerprotocol.Response{}, fmt.Errorf("virtualizer disk response identity does not match request")
	}
	if !response.OK {
		return virtualizerprotocol.Response{}, fmt.Errorf("virtualizer Organizer Package disk operation failed: %s", firstNonEmpty(response.Error, "operation failed"))
	}
	return response, nil
}
