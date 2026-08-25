package runtime

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	virtualizerprotocol "github.com/akive/xallet/backend/protocol/virtualizer"
)

type recordingVirtualizerActionPackage struct {
	invocations []PluginInvocation
}

func (p *recordingVirtualizerActionPackage) ID() string { return "xallet.io/virtualizer-organizer" }

func (p *recordingVirtualizerActionPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove},
	}
}

func (p *recordingVirtualizerActionPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingVirtualizerActionPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingVirtualizerActionPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var request virtualizerprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	response := virtualizerprotocol.Response{
		Protocol: virtualizerprotocol.Version, RequestID: request.RequestID, OK: true,
		Accepted: true, Completed: request.OneShot, Message: "virtualizer action accepted",
	}
	switch request.Operation {
	case virtualizerprotocol.OperationMachineStart:
		response.MachineID, response.PID, response.Alive = request.LoadID, 6123, true
	case virtualizerprotocol.OperationMachineStatus:
		response.MachineID, response.PID, response.Alive = firstNonEmpty(request.MachineID, request.LoadID), 6123, true
	case virtualizerprotocol.OperationMachineStop:
		response.MachineID, response.PID, response.Exited, response.Completed = request.MachineID, 6123, true, true
	case virtualizerprotocol.OperationDiskCreate:
		response.Created, response.Completed = true, true
	case virtualizerprotocol.OperationDiskInfo:
		response.UsageAvailable, response.UsageBytes, response.Completed = true, 4096, true
	case virtualizerprotocol.OperationSnapshotList:
		response.Snapshots, response.Completed = []string{"base", "current"}, true
	}
	payload, _ := json.Marshal(response)
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestPackageVirtualizerAdapterUsesTypedIntentAndHostOnlyEnvironment(t *testing.T) {
	plugin := &recordingVirtualizerActionPackage{}
	adapter := newPackageVirtualizerAdapter(plugin, plugin.ID())
	if adapter == nil {
		t.Fatal("expected Package-backed virtualizer adapter")
	}
	_, err := adapter.Deploy(context.Background(), Manifest{ID: "guest-load"}, &Driver{
		Provider: "generic", CWD: "project", Command: "npm run deploy", Args: []string{"--", "guest"},
		Environment: map[string]string{"DEPLOY_TOKEN": "secret-value"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(plugin.invocations) != 1 || plugin.invocations[0].Operation != pluginprotocol.OperationApply {
		t.Fatalf("unexpected Package invocation: %+v", plugin.invocations)
	}
	var request virtualizerprotocol.Request
	if err := json.Unmarshal(plugin.invocations[0].Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Provider != "generic" || request.WorkingDir != "project" || request.Command != "npm run deploy" {
		t.Fatalf("unexpected typed virtualizer intent: %+v", request)
	}
	if len(request.EnvironmentKeys) != 1 || request.EnvironmentKeys[0] != "DEPLOY_TOKEN" {
		t.Fatalf("expected environment key without value: %+v", request.EnvironmentKeys)
	}
	if plugin.invocations[0].SecretEnvironment["DEPLOY_TOKEN"] != "secret-value" {
		t.Fatalf("expected environment to remain host-only: %+v", plugin.invocations[0].SecretEnvironment)
	}
}

func TestPackageVirtualizerDiskAdapterUsesTypedIntent(t *testing.T) {
	plugin := &recordingVirtualizerActionPackage{}
	adapter := newPackageVirtualizerAdapter(plugin, plugin.ID())
	disk, ok := adapter.(VirtualizerDiskAdapter)
	if !ok {
		t.Fatal("expected selected virtualizer Package to expose disk mechanics")
	}
	created, err := disk.CreateDisk(context.Background(), "/tmp/xallet/disk.img", "20G", "qcow2")
	if err != nil || !created {
		t.Fatalf("expected typed disk creation, created=%t err=%v", created, err)
	}
	usage, available, err := disk.InspectDisk(context.Background(), "/tmp/xallet/disk.img")
	if err != nil || !available || usage != 4096 {
		t.Fatalf("expected typed disk inspection, usage=%d available=%t err=%v", usage, available, err)
	}
	snapshots, err := disk.ListSnapshots(context.Background(), "/tmp/xallet/disk.img")
	if err != nil || len(snapshots) != 2 {
		t.Fatalf("expected typed snapshot list, snapshots=%v err=%v", snapshots, err)
	}
	if len(plugin.invocations) != 3 {
		t.Fatalf("expected three Package invocations, got %d", len(plugin.invocations))
	}
	for _, invocation := range plugin.invocations {
		if invocation.Kind != pluginprotocol.KindOrganizer {
			t.Fatalf("disk invocation escaped Organizer boundary: %+v", invocation)
		}
	}
}

func TestPackageVirtualizerMachineManagerUsesTypedIntent(t *testing.T) {
	plugin := &recordingVirtualizerActionPackage{}
	adapter := newPackageVirtualizerAdapter(plugin, plugin.ID())
	provider, ok := adapter.(VirtualizerMachineProvider)
	if !ok {
		t.Fatal("expected selected virtualizer Package to expose machine mechanics")
	}
	manager, ok := provider.MachineManager(HypervisorQEMU)
	if !ok {
		t.Fatal("expected QEMU machine manager")
	}
	machine, err := manager.Start(context.Background(), VMSpec{
		LoadID: "guest-load", Hypervisor: HypervisorQEMU, Image: "/private/images/guest.raw",
		Disk: "/private/disks/guest.qcow2", Graphics: "headless", Cpus: "4", Memory: "2G",
		Directory: "/private/project", Endpoints: map[string]EndpointSpec{"api": {Target: 80, Published: 8080}},
	}, nil, nil)
	if err != nil || machine.PID() != 6123 || !machine.Alive() {
		t.Fatalf("expected Package-backed machine, machine=%v err=%v", machine, err)
	}
	metadata, ok := machine.(VirtualMachinePackageMetadata)
	if !ok || metadata.PackageID() != plugin.ID() || metadata.MachineID() != "guest-load" {
		t.Fatalf("expected Package machine metadata, metadata=%v ok=%t", metadata, ok)
	}
	var request virtualizerprotocol.Request
	if err := json.Unmarshal(plugin.invocations[0].Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Operation != virtualizerprotocol.OperationMachineStart || request.LoadID != "guest-load" || request.DiskPath != "/private/disks/guest.qcow2" || request.CPUs != "4" {
		t.Fatalf("unexpected typed machine intent: %+v", request)
	}
	if err := machine.Stop(context.Background(), time.Second); err != nil {
		t.Fatal(err)
	}
	if machine.Alive() {
		t.Fatal("Package-backed machine remained alive after stop")
	}
}

func TestPackageVirtualizerMachineManagerRecoversByMachineIdentity(t *testing.T) {
	plugin := &recordingVirtualizerActionPackage{}
	adapter := newPackageVirtualizerAdapter(plugin, plugin.ID())
	provider, ok := adapter.(VirtualizerMachineProvider)
	if !ok {
		t.Fatal("expected selected virtualizer Package to expose machine mechanics")
	}
	manager, ok := provider.MachineManager(HypervisorQEMU)
	if !ok {
		t.Fatal("expected QEMU machine manager")
	}
	recovery, ok := manager.(VirtualMachineRecovery)
	if !ok {
		t.Fatal("expected Package machine manager to expose recovery")
	}
	machine, err := recovery.Recover(context.Background(), "guest-load", "package-machine-7")
	if err != nil || machine.PID() != 6123 || !machine.Alive() {
		t.Fatalf("expected recovered Package machine, machine=%v err=%v", machine, err)
	}
	var request virtualizerprotocol.Request
	if err := json.Unmarshal(plugin.invocations[0].Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Operation != virtualizerprotocol.OperationMachineStatus || request.LoadID != "guest-load" || request.MachineID != "package-machine-7" {
		t.Fatalf("recovery did not use Package machine identity: %+v", request)
	}
}

func TestConfiguredVirtualizerOrganizerPackageIsSelected(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	plugin := &recordingVirtualizerActionPackage{}
	supervisor.plugins.Register(plugin)
	manifest := PluginManifest{
		ID: plugin.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleOrganizer}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove},
		Provides:     []string{"virtualizer.lifecycle"},
	}
	supervisor.configureVirtualizerOrganizerPackagesLocked([]PluginManifest{manifest})
	if supervisor.virtualizerPackage == nil {
		t.Fatal("selected virtualizer Organizer Package was not configured")
	}
	supervisor.configureVirtualizerOrganizerPackagesLocked(nil)
	if supervisor.virtualizerPackage != nil {
		t.Fatal("removed virtualizer Organizer Package remained active")
	}
}

func TestSupervisorUsesSelectedVirtualizerOrganizerPackage(t *testing.T) {
	load := Manifest{
		ID: "cloud-package-load", ServiceID: "worker",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverDeployCommand, Provider: "generic", Command: "npm run deploy", RemoveCommand: "npm run remove",
		}}},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	runner := &recordingRunner{}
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
	if err != nil || state.Status != StatusRunning {
		t.Fatalf("selected virtualizer Organizer Package did not deploy Load: state=%+v err=%v", state, err)
	}
	state, err = supervisor.Stop(context.Background(), load)
	if err != nil || state.Status != StatusStopped {
		t.Fatalf("selected virtualizer Organizer Package did not remove Load: state=%+v err=%v", state, err)
	}
	if len(plugin.invocations) != 2 || plugin.invocations[0].Operation != pluginprotocol.OperationApply || plugin.invocations[1].Operation != pluginprotocol.OperationRemove {
		t.Fatalf("unexpected selected Package operations: %+v", plugin.invocations)
	}
	if len(runner.callsCopy()) != 0 {
		t.Fatalf("host runner was used despite selected virtualizer Organizer Package: %v", runner.callsCopy())
	}
}

func TestSupervisorUsesVirtualizerOrganizerForExternalVMAction(t *testing.T) {
	load := Manifest{
		ID: "external-vm-package-load", ServiceID: "vm-deploy",
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverVirtualMachine, Hypervisor: HypervisorUTM, Image: "xallet-vm/ubuntu:24.04",
		}}},
	}
	store := NewStore(HostDesktop, NewCatalog([]Manifest{load}))
	runner := &recordingRunner{}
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
	if err != nil || state.Status != StatusStopped || state.DesiredStatus != StatusStopped {
		t.Fatalf("expected one-shot external VM action to complete through Package, state=%+v err=%v", state, err)
	}
	if len(plugin.invocations) != 1 || plugin.invocations[0].Operation != pluginprotocol.OperationApply {
		t.Fatalf("unexpected external VM Package invocation: %+v", plugin.invocations)
	}
	var request virtualizerprotocol.Request
	if err := json.Unmarshal(plugin.invocations[0].Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Hypervisor != string(HypervisorUTM) || !request.OneShot || request.Image != "xallet-vm/ubuntu:24.04" {
		t.Fatalf("unexpected external VM intent: %+v", request)
	}
	if len(runner.callsCopy()) != 0 {
		t.Fatalf("host runner executed external VM action despite selected Package: %v", runner.callsCopy())
	}
}
