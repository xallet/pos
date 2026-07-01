package runtime

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
)

var ErrUnsupportedDriver = errors.New("unsupported workload driver")

type Runner interface {
	Run(ctx context.Context, dir string, name string, args ...string) ([]byte, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	return cmd.CombinedOutput()
}

type Supervisor struct {
	root   string
	host   HostKind
	store  *Store
	runner Runner
}

func NewSupervisor(root string, host HostKind, store *Store, runner Runner) *Supervisor {
	if runner == nil {
		runner = ExecRunner{}
	}
	return &Supervisor{
		root:   root,
		host:   host,
		store:  store,
		runner: runner,
	}
}

func (s *Supervisor) Start(ctx context.Context, workload Manifest) (State, error) {
	driver, err := s.driverFor(workload)
	if err != nil {
		return s.store.SetStatus(workload.ID, StatusUnsupported, err.Error()), err
	}

	s.store.SetStatus(workload.ID, StatusStarting, "starting workload")
	out, err := s.runDriver(ctx, driver, "start")
	if len(out) > 0 {
		s.store.AppendLog(workload.ID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(workload.ID, "start failed: %v", err)
		return s.store.SetStatus(workload.ID, StatusFailed, err.Error()), err
	}
	return s.store.SetStatus(workload.ID, StatusRunning, "workload running"), nil
}

func (s *Supervisor) Stop(ctx context.Context, workload Manifest) (State, error) {
	driver, err := s.driverFor(workload)
	if err != nil {
		return s.store.SetStatus(workload.ID, StatusUnsupported, err.Error()), err
	}

	s.store.SetStatus(workload.ID, StatusStopping, "stopping workload")
	out, err := s.runDriver(ctx, driver, "stop")
	if len(out) > 0 {
		s.store.AppendLog(workload.ID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(workload.ID, "stop failed: %v", err)
		return s.store.SetStatus(workload.ID, StatusFailed, err.Error()), err
	}
	return s.store.SetStatus(workload.ID, StatusStopped, "workload stopped"), nil
}

func (s *Supervisor) Restart(ctx context.Context, workload Manifest) (State, error) {
	if _, err := s.Stop(ctx, workload); err != nil {
		state, _ := s.store.Get(workload.ID)
		return state, err
	}
	return s.Start(ctx, workload)
}

func (s *Supervisor) driverFor(workload Manifest) (*Driver, error) {
	target, ok := workload.Hosts[s.host]
	if !ok || !target.Enabled || target.Driver == nil {
		return nil, fmt.Errorf("%w: %s cannot run on %s", ErrUnsupportedDriver, workload.ID, s.host)
	}
	return target.Driver, nil
}

func (s *Supervisor) runDriver(ctx context.Context, driver *Driver, action string) (string, error) {
	switch driver.Kind {
	case DriverCompose:
		return s.runCompose(ctx, driver, action)
	case DriverProcess:
		return s.runProcess(ctx, driver, action)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedDriver, driver.Kind)
	}
}

func (s *Supervisor) runCompose(ctx context.Context, driver *Driver, action string) (string, error) {
	args := []string{"compose"}
	for _, profile := range driver.Profiles {
		args = append(args, "--profile", profile)
	}
	if driver.ComposeFile != "" {
		args = append(args, "-f", driver.ComposeFile)
	}
	switch action {
	case "start":
		args = append(args, "up", "-d")
	case "stop":
		args = append(args, "stop")
	default:
		return "", fmt.Errorf("unknown compose action: %s", action)
	}
	args = append(args, driver.Services...)

	out, err := s.runner.Run(ctx, s.root, "docker", args...)
	return string(out), err
}

func (s *Supervisor) runProcess(ctx context.Context, driver *Driver, action string) (string, error) {
	if action == "stop" {
		return "process stop is not implemented for unmanaged processes", nil
	}
	if driver.Command == "" {
		return "", errors.New("process driver command is required")
	}
	dir := s.root
	if driver.CWD != "" {
		dir = filepath.Join(s.root, driver.CWD)
	}
	out, err := s.runner.Run(ctx, dir, driver.Command, driver.Args...)
	return string(out), err
}
