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

func devContainerLifecycleWorkload() (Manifest, *Driver) {
	workload := Manifest{ID: "dc-lifecycle", ServiceID: "dc-lifecycle"}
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
	return workload, driver
}

func TestDevContainerInitializeCommandsRunOnHost(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	workload, driver := devContainerLifecycleWorkload()
	if err := su.runInitializeCommands(context.Background(), workload, driver); err != nil {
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

	workload, driver := devContainerLifecycleWorkload()
	err := su.runInitializeCommands(context.Background(), workload, driver)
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

func TestDevContainerShutdownCommandsRunOnHost(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	workload, driver := devContainerLifecycleWorkload()
	su.runShutdownCommands(context.Background(), workload, driver)
	calls := runner.callsCopy()
	if len(calls) != 1 || calls[0] != "sh -c echo shutdown-1" {
		t.Fatalf("unexpected shutdown calls: %v", calls)
	}
}

func TestDevContainerShutdownCommandFailureIsNonFatal(t *testing.T) {
	runner := &failingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	workload, driver := devContainerLifecycleWorkload()
	su.runShutdownCommands(context.Background(), workload, driver) // must not panic or error-return
	if len(runner.calls) != 1 {
		t.Fatalf("expected one shutdown call, got %d", len(runner.calls))
	}
}

func TestDevContainerLifecycleNotDrivenForNonDevContainer(t *testing.T) {
	runner := &recordingRunner{}
	store := NewStore(HostDesktop, NewCatalog(nil))
	su := NewSupervisor(t.TempDir(), HostDesktop, store, runner)

	// Plain OCI workload must not invoke lifecycle commands.
	driver := &Driver{Kind: DriverOCI, Image: "example/api:1"}
	workload := Manifest{ID: "oci-1", ServiceID: "oci-1"}
	if err := su.runInitializeCommands(context.Background(), workload, driver); err != nil {
		t.Fatalf("run initialize on oci driver: %v", err)
	}
	su.runShutdownCommands(context.Background(), workload, driver)
	if len(runner.callsCopy()) != 0 {
		t.Fatalf("oci workload should not run devcontainer lifecycle commands, got %v", runner.callsCopy())
	}
}
