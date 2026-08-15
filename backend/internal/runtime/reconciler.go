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
	_ = s.store.MaterializePocketItems()

	for _, load := range s.store.ListRuntimeManifestsForHost(s.host) {
		if ctx.Err() != nil {
			return
		}
		driver, err := s.driverFor(load)
		if err != nil {
			continue
		}
		probeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
		s.reconcileLoad(probeContext, load, driver)
		cancel()
		if control := s.store.ControlPlane(); control != nil {
			if state, ok := s.store.Get(load.ID); ok {
				_, _, _ = control.PublishLocalLoadObservation(state)
				if state.DesiredStatus == StatusRunning {
					_, _, _ = control.AcquireLoadLease(load.ID)
				} else if state.Status == StatusStopped {
					_ = control.ReleaseLoadLease(load.ID)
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

func (s *Supervisor) reconcileLoad(ctx context.Context, load Manifest, driver *Driver) {
	state, ok := s.store.Get(load.ID)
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
		s.reconcileManagedProcess(ctx, load, driver, state)
	case DriverOCI, DriverDevContainer:
		s.reconcileOCI(ctx, load, driver, state)
	case DriverVirtualMachine:
		s.reconcileVirtualMachine(ctx, load, driver)
	case DriverPackage:
		s.reconcilePackage(ctx, load, driver)
	}
}

func (s *Supervisor) reconcilePackage(ctx context.Context, load Manifest, driver *Driver) {
	state, ok := s.store.Get(load.ID)
	if !ok {
		return
	}
	if state.DesiredStatus == StatusStopped {
		s.store.SetStatus(load.ID, StatusStopped, "package load is stopped")
		return
	}
	packageName := driver.Package
	if packageName == "" {
		packageName = load.ServiceID
	}
	if packageName == "" {
		s.store.SetStatus(load.ID, StatusUnsupported, "package runner requires a package name")
		return
	}
	installed, err := (HostPackageAdapter{}).Verify(ctx, packageName, packageName)
	if err != nil {
		s.store.SetStatus(load.ID, StatusFailed, fmt.Sprintf("verify package %s: %v", packageName, err))
		return
	}
	if !installed {
		s.store.SetStatus(load.ID, StatusUnsupported, fmt.Sprintf("package %s is not installed", packageName))
		return
	}
	s.store.SetStatus(load.ID, StatusInstalled, fmt.Sprintf("package %s is installed", packageName))
}

func (s *Supervisor) reconcileVirtualMachine(ctx context.Context, load Manifest, driver *Driver) {
	machine := s.lookupVirtualMachine(load.ID)
	alive := machine != nil && machine.Alive()
	state, _ := s.store.Get(load.ID)
	if state.DesiredStatus == StatusStopped {
		if alive {
			_, _ = s.stopVirtualMachine(ctx, load.ID, driver)
		}
		return
	}
	if isExternalVMHypervisor(driver.Hypervisor) {
		// External hypervisors deploy one-shot and record their own desired
		// state; there is nothing to keep supervised or restart.
		s.store.SetDesiredStatus(load.ID, StatusStopped)
		return
	}
	if manager, ok := s.vmManagerFor(driver.Hypervisor); !ok {
		s.store.SetStatus(load.ID, StatusUnsupported,
			fmt.Sprintf("hypervisor %s has no adapter on this host", driver.Hypervisor))
		return
	} else if !manager.Available() {
		s.store.SetStatus(load.ID, StatusUnsupported,
			fmt.Sprintf("hypervisor %s is not available on this host", driver.Hypervisor))
		return
	}
	if alive {
		s.observeVMGuestHealth(ctx, load.ID, driver)
		return
	}
	if !s.restartAllowed(load, state) || !s.restartDue(state) {
		return
	}
	if _, startErr := s.startVirtualMachine(ctx, load, driver); startErr != nil {
		s.scheduleRestart(load, "restart virtual machine: "+startErr.Error())
		return
	}
	s.store.SetStatus(load.ID, StatusStarting, "virtual machine restarted")
}

func (s *Supervisor) reconcileManagedProcess(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	state State,
) {
	process := s.lookupManagedProcess(load.ID)
	alive := process != nil && process.Alive()
	if state.DesiredStatus == StatusStopped {
		if alive {
			_, _ = s.stopManagedProcess(ctx, load.ID, driver)
		}
		return
	}
	if !alive {
		if !s.restartAllowed(load, state) || !s.restartDue(state) {
			return
		}
		if _, err := s.startManagedProcess(load, driver); err != nil {
			s.scheduleRestart(load, "restart managed process: "+err.Error())
		}
		return
	}
	s.observeHealth(ctx, load, driver, state, func() {
		_, _ = s.stopManagedProcess(ctx, load.ID, driver)
	})
}

func (s *Supervisor) reconcileOCI(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	state State,
) {
	if state.DesiredStatus == StatusStopped {
		if state.Status == StatusRunning || state.Status == StatusStarting || state.Status == StatusFailed {
			_, _ = s.stopOCILoad(ctx, load)
		}
		return
	}

	record, err := s.applicationController.Observe(ctx, load.ID)
	if err == nil && record.Status == ApplicationRunning {
		s.observeHealth(ctx, load, driver, state, func() {
			if _, downErr := s.applicationController.Down(ctx, load.ID); downErr != nil {
				s.store.AppendLog(load.ID, "stop unhealthy managed OCI load: %v", downErr)
			}
		})
		return
	}
	if err != nil {
		if !errors.Is(err, ErrApplicationNotFound) {
			s.store.AppendLog(load.ID, "observe managed OCI load: %v", err)
		}
	}
	if !s.restartAllowed(load, state) || !s.restartDue(state) {
		return
	}
	if _, startErr := s.startOCILoad(ctx, load, driver); startErr != nil {
		s.scheduleRestart(load, "restart managed OCI load: "+startErr.Error())
		return
	}
	s.store.SetStatus(load.ID, StatusStarting, "managed OCI load restarted")
}

func (s *Supervisor) observeHealth(
	ctx context.Context,
	load Manifest,
	driver *Driver,
	state State,
	stop func(),
) {
	result := s.healthProber.Probe(ctx, s.root, load, driver)
	if !result.Configured {
		s.store.RecordHealth(load.ID, HealthNotConfigured, result.Message)
		s.store.SetStatus(load.ID, StatusRunning, "load running")
		if state.Reconcile.RestartAttempts > 0 && processStableFor(state, s.now(), 10*time.Second) {
			s.store.ResetRestart(load.ID)
		}
		return
	}
	if result.Healthy {
		s.store.RecordHealth(load.ID, HealthHealthy, result.Message)
		s.store.SetStatus(load.ID, StatusRunning, "load healthy")
		if state.Reconcile.RestartAttempts > 0 {
			s.store.ResetRestart(load.ID)
		}
		return
	}

	updated := s.store.RecordHealth(load.ID, HealthUnhealthy, result.Message)
	policy := effectiveRestartPolicy(load)
	if updated.Health.ConsecutiveFailures < policy.UnhealthyThreshold {
		s.store.SetStatus(
			load.ID,
			StatusStarting,
			fmt.Sprintf("health probe failing (%d/%d)", updated.Health.ConsecutiveFailures, policy.UnhealthyThreshold),
		)
		return
	}
	s.store.AppendLog(load.ID, "health failure threshold reached: %s", result.Message)
	stop()
	if policy.Mode == "never" {
		s.store.SetStatus(load.ID, StatusFailed, "load unhealthy; automatic restart disabled")
		return
	}
	if !s.restartAllowed(load, updated) {
		return
	}
	s.scheduleRestart(load, "load unhealthy: "+result.Message)
}

func (s *Supervisor) restartAllowed(load Manifest, state State) bool {
	policy := effectiveRestartPolicy(load)
	if policy.Mode == "never" && state.Status == StatusFailed {
		return false
	}
	if policy.MaxAttempts > 0 && state.Reconcile.RestartAttempts >= policy.MaxAttempts {
		s.store.SetStatus(load.ID, StatusFailed, "automatic restart limit reached")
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
