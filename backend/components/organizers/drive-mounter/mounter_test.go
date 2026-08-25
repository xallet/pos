package drivemounter

import (
	"context"
	"encoding/json"
	"testing"

	driveprotocol "github.com/akive/xallet/backend/protocol/drive"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type fakeProcess struct {
	pid       int
	identity  string
	alive     bool
	stopCalls int
}

func (p *fakeProcess) PID() int { return p.pid }

func (p *fakeProcess) Identity() string { return p.identity }

func (p *fakeProcess) Alive() bool { return p.alive }

func (p *fakeProcess) Stop(context.Context) error {
	p.stopCalls++
	p.alive = false
	return nil
}

type fakeProcessFactory struct {
	command   string
	directory string
	args      []string
	process   *fakeProcess
}

func (f *fakeProcessFactory) Start(command, directory string, args ...string) (Process, error) {
	f.command, f.directory, f.args = command, directory, append([]string(nil), args...)
	f.process = &fakeProcess{pid: 4201, identity: "fake-drive-process", alive: true}
	return f.process, nil
}

type fakeCommandRunner struct {
	directory string
	command   string
	args      []string
}

func (r *fakeCommandRunner) Run(context.Context, string, string, ...string) ([]byte, error) {
	return nil, nil
}

func (r *fakeCommandRunner) record(_ context.Context, directory, command string, args ...string) {
	r.directory, r.command, r.args = directory, command, append([]string(nil), args...)
}

type recordingCommandRunner struct{ fakeCommandRunner }

func (r *recordingCommandRunner) Run(ctx context.Context, directory, command string, args ...string) ([]byte, error) {
	r.record(ctx, directory, command, args...)
	return nil, nil
}

func drivePluginRequest(t *testing.T, operation string, input driveprotocol.Request) pluginprotocol.Request {
	t.Helper()
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-" + operation,
		Operation: operation, Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
		Intent: payload,
	}
}

func TestHandlerMountsAndUnmountsThroughDrivePackage(t *testing.T) {
	factory := &fakeProcessFactory{}
	runner := &recordingCommandRunner{}
	handler := NewHandler(Config{ProcessFactory: factory, Runner: runner})
	input := driveprotocol.NewMountRequest("mount-1", "disk-1", "drive-1", "box", "/Apps", t.TempDir(), "secrets:box")

	mounted := handler.Handle(drivePluginRequest(t, pluginprotocol.OperationApply, input))
	if !mounted.OK || mounted.Result == nil || mounted.Result.Status != "mounted" {
		t.Fatalf("unexpected mount response: %+v", mounted)
	}
	if factory.command != "rclone" || factory.args[0] != "mount" || factory.args[1] != "box:/Apps" || factory.args[len(factory.args)-1] != "off" {
		t.Fatalf("unexpected mount command: command=%q args=%v", factory.command, factory.args)
	}
	if factory.process == nil || factory.process.PID() != 4201 {
		t.Fatalf("mount process was not retained: %+v", factory.process)
	}

	duplicate := handler.Handle(drivePluginRequest(t, pluginprotocol.OperationApply, input))
	if duplicate.OK {
		t.Fatal("expected duplicate drive mount to be rejected")
	}

	unmount := driveprotocol.NewUnmountRequest("unmount-1", input.DiskID, input.DriveID, input.Provider, input.RootFolder, input.MountPoint, input.SecretRef)
	removed := handler.Handle(drivePluginRequest(t, pluginprotocol.OperationRemove, unmount))
	if !removed.OK || removed.Result == nil || removed.Result.Status != "unmounted" {
		t.Fatalf("unexpected unmount response: %+v", removed)
	}
	if factory.process.stopCalls != 1 || runner.command != "fusermount" || runner.args[0] != "-u" {
		t.Fatalf("drive process or unmount command was not owned by Package: stops=%d command=%q args=%v", factory.process.stopCalls, runner.command, runner.args)
	}
}

func TestHandlerCloseStopsDriveProcesses(t *testing.T) {
	factory := &fakeProcessFactory{}
	runner := &recordingCommandRunner{}
	handler := NewHandler(Config{ProcessFactory: factory, Runner: runner})
	input := driveprotocol.NewMountRequest("mount-1", "disk-1", "drive-1", "box", "", t.TempDir(), "")
	if response := handler.Handle(drivePluginRequest(t, pluginprotocol.OperationApply, input)); !response.OK {
		t.Fatalf("mount failed: %+v", response)
	}
	if err := handler.Close(context.Background()); err != nil {
		t.Fatalf("close Package: %v", err)
	}
	if factory.process.stopCalls != 1 || factory.process.Alive() || runner.command != "fusermount" {
		t.Fatalf("Package close did not stop drive process: %+v", factory.process)
	}
}

func TestHandlerRejectsInvalidDriveIntent(t *testing.T) {
	handler := NewHandler(Config{})
	response := handler.Handle(drivePluginRequest(t, pluginprotocol.OperationApply, driveprotocol.Request{Protocol: driveprotocol.Version, RequestID: "invalid", Operation: driveprotocol.OperationMount}))
	if response.OK || response.Error == "" {
		t.Fatalf("expected invalid drive intent error: %+v", response)
	}
}
