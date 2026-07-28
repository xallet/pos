package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const defaultReconcileInterval = 10 * time.Second

func (s *Supervisor) StartReconciler(ctx context.Context, catalog Catalog, interval time.Duration) {
	if interval <= 0 {
		interval = defaultReconcileInterval
	}
	go func() {
		s.ReconcileOnce(ctx, catalog)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.ReconcileOnce(ctx, catalog)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (s *Supervisor) ReconcileOnce(ctx context.Context, catalog Catalog) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()

	for _, workload := range catalog.ForHost(s.host) {
		if ctx.Err() != nil {
			return
		}
		driver, err := s.driverFor(workload)
		if err != nil {
			continue
		}
		probeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
		s.reconcileWorkload(probeContext, workload, driver)
		cancel()
	}
}

func (s *Supervisor) reconcileWorkload(ctx context.Context, workload Manifest, driver *Driver) {
	state, ok := s.store.Get(workload.ID)
	if !ok {
		return
	}
	if state.DesiredStatus == "" {
		state.DesiredStatus = StatusStopped
	}

	switch driver.Kind {
	case DriverProcess:
		if !managesLongRunningProcess(driver) {
			return
		}
		s.reconcileManagedProcess(ctx, workload, driver, state)
	case DriverCompose:
		s.reconcileCompose(ctx, workload, driver, state)
	}
}

func (s *Supervisor) reconcileManagedProcess(
	ctx context.Context,
	workload Manifest,
	driver *Driver,
	state State,
) {
	process := s.lookupManagedProcess(workload.ID)
	alive := process != nil && process.Alive()
	if state.DesiredStatus == StatusStopped {
		if alive {
			_, _ = s.stopManagedProcess(ctx, workload.ID, driver)
		}
		return
	}
	if !alive {
		if !s.restartAllowed(workload, state) || !s.restartDue(state) {
			return
		}
		if _, err := s.startManagedProcess(workload, driver); err != nil {
			s.scheduleRestart(workload, "restart managed process: "+err.Error())
		}
		return
	}
	s.observeHealth(ctx, workload, driver, state, func() {
		_, _ = s.stopManagedProcess(ctx, workload.ID, driver)
	})
}

func (s *Supervisor) reconcileCompose(
	ctx context.Context,
	workload Manifest,
	driver *Driver,
	state State,
) {
	if state.DesiredStatus == StatusStopped {
		if state.Status == StatusRunning || state.Status == StatusStarting || state.Status == StatusFailed {
			_, _ = s.runCompose(ctx, driver, "stop")
			s.store.SetStatus(workload.ID, StatusStopped, "Compose workload matches stopped desired state")
		}
		return
	}

	running, observation, err := s.composeRunning(ctx, driver)
	if err != nil {
		s.store.AppendLog(workload.ID, "observe Compose workload: %v", err)
		if s.restartAllowed(workload, state) && s.restartDue(state) {
			s.scheduleRestart(workload, "observe Compose workload: "+err.Error())
		}
		return
	}
	if !running {
		if !s.restartAllowed(workload, state) || !s.restartDue(state) {
			return
		}
		output, startErr := s.runCompose(ctx, driver, "start")
		if strings.TrimSpace(output) != "" {
			s.store.AppendLog(workload.ID, "%s", output)
		}
		if startErr != nil {
			s.scheduleRestart(workload, "restart Compose workload: "+startErr.Error())
			return
		}
		s.store.SetStatus(workload.ID, StatusStarting, "Compose workload restarted")
		return
	}
	if observation != "" && state.Message != observation {
		s.store.SetStatus(workload.ID, state.Status, observation)
	}
	s.observeHealth(ctx, workload, driver, state, func() {
		_, _ = s.runCompose(ctx, driver, "stop")
	})
}

func (s *Supervisor) composeRunning(ctx context.Context, driver *Driver) (bool, string, error) {
	args := []string{"compose"}
	for _, profile := range driver.Profiles {
		args = append(args, "--profile", profile)
	}
	if driver.ComposeFile != "" {
		args = append(args, "-f", driver.ComposeFile)
	}
	args = append(args, "ps", "--status", "running", "--services")
	output, err := s.runner.Run(ctx, s.root, nil, "docker", args...)
	if err != nil {
		return false, "", err
	}
	running := map[string]bool{}
	for _, service := range strings.Fields(string(output)) {
		running[service] = true
	}
	for _, service := range driver.Services {
		if !running[service] {
			return false, "Compose service " + service + " is not running", nil
		}
	}
	return true, "Compose services are running", nil
}

func (s *Supervisor) observeHealth(
	ctx context.Context,
	workload Manifest,
	driver *Driver,
	state State,
	stop func(),
) {
	result := s.healthProber.Probe(ctx, s.root, workload, driver)
	if !result.Configured {
		s.store.RecordHealth(workload.ID, HealthNotConfigured, result.Message)
		s.store.SetStatus(workload.ID, StatusRunning, "workload running")
		if state.Reconcile.RestartAttempts > 0 && processStableFor(state, s.now(), 10*time.Second) {
			s.store.ResetRestart(workload.ID)
		}
		return
	}
	if result.Healthy {
		s.store.RecordHealth(workload.ID, HealthHealthy, result.Message)
		s.store.SetStatus(workload.ID, StatusRunning, "workload healthy")
		if state.Reconcile.RestartAttempts > 0 {
			s.store.ResetRestart(workload.ID)
		}
		return
	}

	updated := s.store.RecordHealth(workload.ID, HealthUnhealthy, result.Message)
	policy := effectiveRestartPolicy(workload)
	if updated.Health.ConsecutiveFailures < policy.UnhealthyThreshold {
		s.store.SetStatus(
			workload.ID,
			StatusStarting,
			fmt.Sprintf("health probe failing (%d/%d)", updated.Health.ConsecutiveFailures, policy.UnhealthyThreshold),
		)
		return
	}
	s.store.AppendLog(workload.ID, "health failure threshold reached: %s", result.Message)
	stop()
	if policy.Mode == "never" {
		s.store.SetStatus(workload.ID, StatusFailed, "workload unhealthy; automatic restart disabled")
		return
	}
	if !s.restartAllowed(workload, updated) {
		return
	}
	s.scheduleRestart(workload, "workload unhealthy: "+result.Message)
}

func (s *Supervisor) restartAllowed(workload Manifest, state State) bool {
	policy := effectiveRestartPolicy(workload)
	if policy.Mode == "never" && state.Status == StatusFailed {
		return false
	}
	if policy.MaxAttempts > 0 && state.Reconcile.RestartAttempts >= policy.MaxAttempts {
		s.store.SetStatus(workload.ID, StatusFailed, "automatic restart limit reached")
		return false
	}
	return true
}

func (s *Supervisor) restartDue(state State) bool {
	return state.Reconcile.NextRestartAt == nil || !s.now().Before(*state.Reconcile.NextRestartAt)
}

func processStableFor(state State, now time.Time, duration time.Duration) bool {
	return state.Process == nil || now.Sub(state.Process.StartedAt) >= duration
}
