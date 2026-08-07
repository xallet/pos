package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// isExternalVMHypervisor reports whether a hypervisor owns its guest outside of
// a supervised process handle. Both deploy-command and utm execute a one-shot
// virtualiser command instead of returning a long-running machine.
func isExternalVMHypervisor(hypervisor VMHypervisor) bool {
	switch hypervisor {
	case HypervisorDeployCommand, HypervisorUTM:
		return true
	default:
		return false
	}
}

// runExternalVMCommand executes a remote or local virtualiser through the
// generic deploy-command fallback. It is a one-shot operation: the command owns
// the VM lifecycle and Xallet records only the result. When the manifest does
// not pin a command, the utm adapter synthesizes one from utmctl.
func (s *Supervisor) runExternalVMCommand(ctx context.Context, workload Manifest, driver *Driver) (State, error) {
	workloadID := workload.ID
	command := externalVMCommand(driver)
	fields := strings.Fields(strings.TrimSpace(command))
	if len(fields) == 0 {
		err := fmt.Errorf("%s hypervisor requires a command", driver.Hypervisor)
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}
	s.store.SetStatus(workloadID, StatusStarting, "deploying virtual machine")
	out, err := s.runner.Run(ctx, s.root, driver.Environment, fields[0], fields[1:]...)
	if len(out) > 0 {
		s.store.AppendLog(workloadID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(workloadID, "deploy failed: %v", err)
		s.store.SetDesiredStatus(workloadID, StatusStopped)
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}
	s.store.SetDesiredStatus(workloadID, StatusStopped)
	return s.store.SetStatus(workloadID, StatusStopped, "virtual machine deployed"), nil
}

// runExternalVMStop stops an externally managed guest. utm guests are stopped
// with utmctl; deploy-command has no stop verb and reports the workload as
// already stopped.
func (s *Supervisor) runExternalVMStop(ctx context.Context, workload Manifest, driver *Driver) (State, error) {
	workloadID := workload.ID
	if driver.Hypervisor != HypervisorUTM {
		return s.store.SetStatus(workloadID, StatusStopped, "deploy workload is not running"), nil
	}
	command := externalVMStopCommand(driver)
	fields := strings.Fields(command)
	if len(fields) == 0 {
		err := errors.New("utm hypervisor requires a stop command")
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}
	s.store.SetStatus(workloadID, StatusStopping, "stopping virtual machine")
	out, err := s.runner.Run(ctx, s.root, driver.Environment, fields[0], fields[1:]...)
	if len(out) > 0 {
		s.store.AppendLog(workloadID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(workloadID, "utm stop failed: %v", err)
		return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
	}
	return s.store.SetStatus(workloadID, StatusStopped, "virtual machine stopped"), nil
}

// externalVMCommand returns the virtualiser command for an external hypervisor.
// utm defaults to utmctl boot of a workload-scoped library; an explicit
// driver.command always wins so operators can pin a named UTM configuration.
func externalVMCommand(driver *Driver) string {
	if command := strings.TrimSpace(driver.Command); command != "" {
		return command
	}
	if driver.Hypervisor == HypervisorUTM {
		return "utmctl boot " + utmInstanceName(driver)
	}
	return ""
}

func externalVMStopCommand(driver *Driver) string {
	if command := strings.TrimSpace(driver.Command); command != "" {
		return command
	}
	return "utmctl stop " + utmInstanceName(driver)
}

// utmInstanceName derives a stable UTM configuration/library name from the
// declared image so the same workload maps to the same guest across runs.
func utmInstanceName(driver *Driver) string {
	name := strings.TrimSpace(driver.Image)
	if name == "" {
		name = "xallet"
	}
	name = strings.NewReplacer("/", "-", "\\", "-", ":", "-", "..", "_").Replace(name)
	return name
}
