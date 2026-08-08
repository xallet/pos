package runtime

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const defaultReconcileInterval = 10 * time.Second

const defaultOrphanSweepInterval = 30 * time.Second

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
			case <-s.reconcileWake:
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

	for _, workload := range s.store.ListRuntimeManifestsForHost(s.host) {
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
		if control := s.store.ControlPlane(); control != nil {
			if state, ok := s.store.Get(workload.ID); ok {
				_, _, _ = control.PublishLocalWorkloadObservation(state)
				if state.DesiredStatus == StatusRunning {
					_, _, _ = control.AcquireWorkloadLease(workload.ID)
				} else if state.Status == StatusStopped {
					_ = control.ReleaseWorkloadLease(workload.ID)
				}
			}
		}
	}
	s.reconcileApplications(ctx)
	s.reconcileOrphans(ctx)
}

func (s *Supervisor) reconcileOrphans(ctx context.Context) {
	now := s.now()
	if !s.lastOrphanSweep.IsZero() && now.Sub(s.lastOrphanSweep) < defaultOrphanSweepInterval {
		return
	}
	s.lastOrphanSweep = now
	for _, failure := range s.applicationController.ReconcileOrphans(ctx) {
		if ctx.Err() != nil {
			return
		}
		s.store.AppendLog("orphan-sweep", "%v", failure)
	}
}

func (s *Supervisor) reconcileApplications(ctx context.Context) {
	for _, record := range s.store.ListApplications() {
		if ctx.Err() != nil {
			return
		}
		switch record.Desired {
		case ApplicationRunning:
			observeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
			observed, err := s.applicationController.Observe(observeContext, record.ID)
			cancel()
			if err == nil && observed.Status == ApplicationRunning {
				continue
			}
			startContext, startCancel := context.WithTimeout(ctx, 2*time.Minute)
			_, _ = s.applicationController.Up(startContext, record.ID)
			startCancel()
		case ApplicationStopped:
			if len(record.Instances) == 0 && record.Status == ApplicationStopped {
				continue
			}
			stopContext, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, _ = s.applicationController.Down(stopContext, record.ID)
			cancel()
		}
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
	case DriverOCI, DriverDevContainer:
		s.reconcileOCI(ctx, workload, driver, state)
	case DriverVirtualMachine:
		s.reconcileVirtualMachine(ctx, workload, driver)
	}
}

func (s *Supervisor) reconcileVirtualMachine(ctx context.Context, workload Manifest, driver *Driver) {
	machine := s.lookupVirtualMachine(workload.ID)
	alive := machine != nil && machine.Alive()
	state, _ := s.store.Get(workload.ID)
	if state.DesiredStatus == StatusStopped {
		if alive {
			_, _ = s.stopVirtualMachine(ctx, workload.ID, driver)
		}
		return
	}
	if isExternalVMHypervisor(driver.Hypervisor) {
		// External hypervisors deploy one-shot and record their own desired
		// state; there is nothing to keep supervised or restart.
		s.store.SetDesiredStatus(workload.ID, StatusStopped)
		return
	}
	if manager, ok := s.vmManagerFor(driver.Hypervisor); !ok {
		s.store.SetStatus(workload.ID, StatusUnsupported,
			fmt.Sprintf("hypervisor %s has no adapter on this host", driver.Hypervisor))
		return
	} else if !manager.Available() {
		s.store.SetStatus(workload.ID, StatusUnsupported,
			fmt.Sprintf("hypervisor %s is not available on this host", driver.Hypervisor))
		return
	}
	if alive {
		s.observeVMGuestHealth(ctx, workload.ID, driver)
		return
	}
	if !s.restartAllowed(workload, state) || !s.restartDue(state) {
		return
	}
	if _, startErr := s.startVirtualMachine(ctx, workload, driver); startErr != nil {
		s.scheduleRestart(workload, "restart virtual machine: "+startErr.Error())
		return
	}
	s.store.SetStatus(workload.ID, StatusStarting, "virtual machine restarted")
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

func (s *Supervisor) reconcileOCI(
	ctx context.Context,
	workload Manifest,
	driver *Driver,
	state State,
) {
	if state.DesiredStatus == StatusStopped {
		if state.Status == StatusRunning || state.Status == StatusStarting || state.Status == StatusFailed {
			_, _ = s.stopOCIWorkload(ctx, workload)
		}
		return
	}

	record, err := s.applicationController.Observe(ctx, workload.ID)
	if err == nil && record.Status == ApplicationRunning {
		s.observeHealth(ctx, workload, driver, state, func() {
			if _, downErr := s.applicationController.Down(ctx, workload.ID); downErr != nil {
				s.store.AppendLog(workload.ID, "stop unhealthy managed OCI workload: %v", downErr)
			}
		})
		return
	}
	if err != nil {
		if !errors.Is(err, ErrApplicationNotFound) {
			s.store.AppendLog(workload.ID, "observe managed OCI workload: %v", err)
		}
	}
	if !s.restartAllowed(workload, state) || !s.restartDue(state) {
		return
	}
	if _, startErr := s.startOCIWorkload(ctx, workload, driver); startErr != nil {
		s.scheduleRestart(workload, "restart managed OCI workload: "+startErr.Error())
		return
	}
	s.store.SetStatus(workload.ID, StatusStarting, "managed OCI workload restarted")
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
