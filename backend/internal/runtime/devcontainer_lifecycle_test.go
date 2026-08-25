package runtime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// failingRunner fails every command with a sentinel error so we can assert
// initialize failure propagation without touching a real shell.
type failingRunner struct {
	calls []string
}

func (r *failingRunner) Run(_ context.Context, _ string, _ map[string]string, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, strings.Join(append([]string{name}, args...), " "))
	return []byte("boom"), errors.New("command failed")
}

func devContainerLifecycleLoad() (Manifest, *Driver) {
	load := Manifest{ID: "dc-lifecycle", ServiceID: "dc-lifecycle"}
	driver := &Driver{
		Kind: DriverDevContainer,
		DevContainer: &DevContainerSpec{
			Image:             "mcr.microsoft.com/devcontainers/base:ubuntu",
			InitializeCommand: DevContainerCommand{"echo init-1", "echo init-2"},
			ShutdownCommand:   DevContainerCommand{"echo shutdown-1"},
			PostCreateCommand: DevContainerCommand{"echo post-create"},
			PostStartCommand:  DevContainerCommand{"echo post-start"},
		},
	}
	return load, driver
}

func TestDevContainerInitializeCommandsRunOnHost(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	load, driver := devContainerLifecycleLoad()
	if err := su.runInitializeCommands(context.Background(), load, driver); err != nil {
		t.Fatalf("run initialize commands: %v", err)
	}
	calls := runner.callsCopy()
	if len(calls) != 2 {
		t.Fatalf("expected 2 initialize calls, got %v", calls)
	}
	if calls[0] != "sh -c echo init-1" || calls[1] != "sh -c echo init-2" {
		t.Fatalf("unexpected initialize calls: %v", calls)
	}
}

func TestDevContainerInitializeCommandFailureAbortsStartup(t *testing.T) {
	runner := &failingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	load, driver := devContainerLifecycleLoad()
	err := su.runInitializeCommands(context.Background(), load, driver)
	if err == nil {
		t.Fatal("expected initialize failure to propagate")
	}
	if !strings.Contains(err.Error(), "initialize") {
		t.Fatalf("expected initialize stage in error, got %v", err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("expected failure to stop after first command, got %d calls", len(runner.calls))
	}
}

func TestDevContainerInitializeCommandsUseSelectedScriptWorker(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)
	plugin := &recordingScriptPlugin{}
	su.reconcileMu.Lock()
	su.scriptPackage = plugin
	su.allowScriptFallback = false
	su.reconcileMu.Unlock()

	load, driver := devContainerLifecycleLoad()
	if err := su.runInitializeCommands(context.Background(), load, driver); err != nil {
		t.Fatalf("run initialize commands through Script Worker: %v", err)
	}
	if len(runner.callsCopy()) != 0 {
		t.Fatalf("host runner executed despite selected Script Worker: %v", runner.callsCopy())
	}
	wantCommand, _, err := loadShellCommand(LoadShellAuto, "echo init-2")
	if err != nil {
		t.Fatal(err)
	}
	if plugin.invocation.Driver == nil || plugin.invocation.Driver.Command != wantCommand {
		t.Fatalf("Script Worker did not receive lifecycle command: %+v", plugin.invocation)
	}
}

func TestDevContainerInitializeCommandsRequireScriptWorkerInComposedRuntime(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)
	su.SetScriptPackageFallback(false)

	load, driver := devContainerLifecycleLoad()
	err := su.runInitializeCommands(context.Background(), load, driver)
	if err == nil || !strings.Contains(err.Error(), "script Worker Package") {
		t.Fatalf("expected missing Script Worker error, got %v", err)
	}
	if len(runner.callsCopy()) != 0 {
		t.Fatalf("host runner executed without a selected Script Worker: %v", runner.callsCopy())
	}
}

func TestDevContainerShutdownCommandsRunOnHost(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	load, driver := devContainerLifecycleLoad()
	su.runShutdownCommands(context.Background(), load, driver)
	calls := runner.callsCopy()
	if len(calls) != 1 || calls[0] != "sh -c echo shutdown-1" {
		t.Fatalf("unexpected shutdown calls: %v", calls)
	}
}

func TestDevContainerShutdownCommandFailureIsNonFatal(t *testing.T) {
	runner := &failingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	load, driver := devContainerLifecycleLoad()
	su.runShutdownCommands(context.Background(), load, driver) // must not panic or error-return
	if len(runner.calls) != 1 {
		t.Fatalf("expected one shutdown call, got %d", len(runner.calls))
	}
}

func TestDevContainerLifecycleNotDrivenForNonDevContainer(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	// Plain OCI load must not invoke lifecycle commands.
	driver := &Driver{Kind: DriverOCI, Image: "example/api:1"}
	load := Manifest{ID: "oci-1", ServiceID: "oci-1"}
	if err := su.runInitializeCommands(context.Background(), load, driver); err != nil {
		t.Fatalf("run initialize on oci driver: %v", err)
	}
	su.runShutdownCommands(context.Background(), load, driver)
	if len(runner.callsCopy()) != 0 {
		t.Fatalf("oci load should not run devcontainer lifecycle commands, got %v", runner.callsCopy())
	}
}
