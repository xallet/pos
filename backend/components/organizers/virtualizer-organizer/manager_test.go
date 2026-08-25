package virtualizerorganizer

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	virtualizerprotocol "github.com/akive/xallet/backend/protocol/virtualizer"
)

type fakeMachine struct {
	pid   int
	alive bool
}

func (m *fakeMachine) PID() int                   { return m.pid }
func (m *fakeMachine) Alive() bool                { return m.alive }
func (m *fakeMachine) Wait() error                { return nil }
func (m *fakeMachine) ExitCode() *int             { return nil }
func (m *fakeMachine) Stop(context.Context) error { m.alive = false; return nil }

type fakeMachineRunner struct {
	machine *fakeMachine
}

func (r *fakeMachineRunner) Start(context.Context, virtualizerprotocol.Request) (RunningMachine, error) {
	if r.machine == nil {
		r.machine = &fakeMachine{pid: 4123, alive: true}
	}
	return r.machine, nil
}

type recordingRunner struct {
	directory string
	command   string
	args      []string
}

type diskRunner struct {
	commands []string
}

func (r *diskRunner) Run(_ context.Context, _ string, command string, args ...string) ([]byte, error) {
	r.commands = append(r.commands, command+" "+strings.Join(args, " "))
	if command == "qemu-img" && len(args) >= 2 && args[0] == "info" {
		return []byte(`{"actual-size":4096}`), nil
	}
	if command == "qemu-img" && len(args) >= 2 && args[0] == "snapshot" && args[1] == "-l" {
		return []byte("Snapshot list:\nID TAG\n1 base 0 B\n2 current 0 B\n"), nil
	}
	return []byte("private native output"), nil
}

func (r *recordingRunner) Run(_ context.Context, directory, command string, args ...string) ([]byte, error) {
	r.directory, r.command, r.args = directory, command, append([]string(nil), args...)
	return []byte("native output must stay private"), nil
}

func TestHandlerExecutesTypedDeployIntentWithoutReturningNativeOutput(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{Runner: runner})
	input := virtualizerprotocol.NewRequest("deploy-1", virtualizerprotocol.OperationDeploy)
	input.WorkingDir = "/private/project"
	input.Command = "npm run deploy"
	input.Args = []string{"--", "demo"}
	input.EnvironmentKeys = []string{"DEPLOY_TOKEN"}
	intent, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "deploy-1:apply", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if !response.OK || response.Result == nil || len(response.Result.Output) != 0 {
		t.Fatalf("expected sanitized accepted response, got %+v", response)
	}
	if runner.command != "npm" || strings.Join(runner.args, " ") != "run deploy -- demo" || runner.directory != "/private/project" {
		t.Fatalf("unexpected command boundary: directory=%q command=%q args=%v", runner.directory, runner.command, runner.args)
	}
}

func TestHandlerTreatsMissingRemovalCommandAsNoOp(t *testing.T) {
	handler := NewHandler(Config{Runner: &recordingRunner{}})
	input := virtualizerprotocol.NewRequest("remove-1", virtualizerprotocol.OperationRemove)
	intent, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "remove-1:remove", Operation: pluginprotocol.OperationRemove,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if !response.OK || response.Result == nil || response.Result.Output != "" {
		t.Fatalf("expected sanitized removal response, got %+v", response)
	}
}

func TestHandlerSynthesizesUTMOneShotLifecycle(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{Runner: runner})
	input := virtualizerprotocol.NewRequest("utm-1", virtualizerprotocol.OperationDeploy)
	input.Hypervisor, input.Image, input.OneShot = "utm", "xallet-vm/ubuntu:24.04", true
	intent, _ := json.Marshal(input)
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "utm-1:apply", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if !response.OK || response.Result == nil || len(response.Result.Output) != 0 {
		t.Fatalf("expected sanitized UTM response, got %+v", response)
	}
	var result virtualizerprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &result); err != nil {
		t.Fatal(err)
	}
	if !result.Completed || runner.command != "utmctl" || strings.Join(runner.args, " ") != "boot xallet-vm-ubuntu-24.04" {
		t.Fatalf("unexpected one-shot UTM action: result=%+v command=%q args=%v", result, runner.command, runner.args)
	}
}

func TestHandlerOwnsTypedVirtualizerDiskOperations(t *testing.T) {
	runner := &diskRunner{}
	handler := NewHandler(Config{Runner: runner})
	diskPath := t.TempDir() + "/disk.img"
	request := func(operation virtualizerprotocol.Operation, envelope string) virtualizerprotocol.Response {
		input := virtualizerprotocol.NewRequest("disk-1", operation)
		input.DiskPath, input.DiskFormat, input.DiskSize = diskPath, "qcow2", "20G"
		input.SnapshotName, input.Retention = "base", 2
		intent, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		response := handler.Handle(pluginprotocol.Request{
			Protocol: pluginprotocol.Version, RequestID: "disk-1:" + envelope, Operation: envelope,
			Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
		})
		if !response.OK || response.Result == nil || response.Result.Output != "" {
			t.Fatalf("expected sanitized disk response for %s, got %+v", operation, response)
		}
		var result virtualizerprotocol.Response
		if err := json.Unmarshal(response.Result.Payload, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	created := request(virtualizerprotocol.OperationDiskCreate, pluginprotocol.OperationApply)
	if !created.Created || !created.Completed {
		t.Fatalf("expected disk creation result, got %+v", created)
	}
	info := request(virtualizerprotocol.OperationDiskInfo, pluginprotocol.OperationObserve)
	if !info.UsageAvailable || info.UsageBytes != 4096 {
		t.Fatalf("expected typed disk usage, got %+v", info)
	}
	request(virtualizerprotocol.OperationDiskResize, pluginprotocol.OperationApply)
	request(virtualizerprotocol.OperationSnapshotCreate, pluginprotocol.OperationApply)
	listed := request(virtualizerprotocol.OperationSnapshotList, pluginprotocol.OperationObserve)
	if len(listed.Snapshots) != 2 || listed.Snapshots[0] != "base" {
		t.Fatalf("expected typed snapshots, got %+v", listed)
	}
	request(virtualizerprotocol.OperationSnapshotRestore, pluginprotocol.OperationApply)
	request(virtualizerprotocol.OperationDiskDelete, pluginprotocol.OperationApply)
}

func TestHandlerOwnsTypedVirtualMachineLifecycle(t *testing.T) {
	runner := &fakeMachineRunner{}
	handler := NewHandler(Config{Runner: &recordingRunner{}, Machine: runner})
	request := virtualizerprotocol.NewRequest("machine-1", virtualizerprotocol.OperationMachineStart)
	request.LoadID = "machine-load"
	request.Hypervisor = "qemu"
	request.Image = "/private/images/guest.raw"
	request.WorkingDir = "/private/project"
	call := func(operation virtualizerprotocol.Operation, envelope string) virtualizerprotocol.Response {
		request.Operation = operation
		payload, marshalErr := json.Marshal(request)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		response := handler.Handle(pluginprotocol.Request{
			Protocol: pluginprotocol.Version, RequestID: "machine-1:" + envelope, Operation: envelope,
			Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: payload,
		})
		if !response.OK || response.Result == nil || response.Result.Output != "" {
			t.Fatalf("expected sanitized machine response for %s, got %+v", operation, response)
		}
		var result virtualizerprotocol.Response
		if err := json.Unmarshal(response.Result.Payload, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	started := call(virtualizerprotocol.OperationMachineStart, pluginprotocol.OperationApply)
	if !started.Accepted || started.MachineID != "machine-load" || started.PID != 4123 || !started.Alive {
		t.Fatalf("unexpected machine start response: %+v", started)
	}
	status := call(virtualizerprotocol.OperationMachineStatus, pluginprotocol.OperationObserve)
	if !status.Completed || !status.Alive || status.PID != 4123 {
		t.Fatalf("unexpected machine status response: %+v", status)
	}
	stopped := call(virtualizerprotocol.OperationMachineStop, pluginprotocol.OperationRemove)
	if !stopped.Completed || !stopped.Exited || stopped.Alive {
		t.Fatalf("unexpected machine stop response: %+v", stopped)
	}
	if runner.machine == nil || runner.machine.alive {
		t.Fatal("machine runner did not receive stop")
	}
}
