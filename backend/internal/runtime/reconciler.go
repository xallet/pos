package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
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
	for _, pocket := range s.store.ListPocketRecords() {
		if ctx.Err() != nil {
			return
		}
		probeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
		_ = s.reconcilePocketOrganizer(probeContext, pocket)
		cancel()
	}

	for _, load := range s.store.ListRuntimeManifestsForHost(s.host) {
		if ctx.Err() != nil {
			return
		}
		if !s.organizerAllowsLoad(load) {
			continue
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
	s.reconcileOrphans(ctx)
}

// organizerAllowsLoad ensures a Pocket-level organizer has applied its target
// state before Xallet starts the Pocket's live Loads. This prevents a pending
// Terraform or Kubernetes plan from being bypassed by the normal Item loop.
func (s *Supervisor) organizerAllowsLoad(load Manifest) bool {
	pocketID := s.store.PocketIDForLoad(load.ID)
	if pocketID == "" {
		return true
	}
	pocket, ok := s.store.GetPocketRecord(pocketID)
	if !ok || pocket.Organizer == nil || pocket.OrganizerState.Status == StatusRunning {
		return true
	}
	if state, exists := s.store.Get(load.ID); exists && state.DesiredStatus != StatusStopped && state.Status != StatusApprovalRequired {
		s.store.SetStatus(load.ID, StatusApprovalRequired, "pocket organizer is not applied")
	}
	return false
}

func (s *Supervisor) reconcileOrphans(ctx context.Context) {
	now := s.now()
	if !s.lastOrphanSweep.IsZero() && now.Sub(s.lastOrphanSweep) < defaultOrphanSweepInterval {
		return
	}
	s.lastOrphanSweep = now
	for _, failure := range s.pocketController.ReconcileOrphans(ctx) {
		if ctx.Err() != nil {
			return
		}
		s.store.AppendLog("orphan-sweep", "%v", failure)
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
		if load.ApplicationID != "" {
			s.reconcileApplicationLoad(ctx, load, state)
			return
		}
		s.reconcileOCI(ctx, load, driver, state)
	case DriverVirtualMachine:
		s.reconcileVirtualMachine(ctx, load, driver)
	case DriverPackage:
		s.reconcilePackage(ctx, load, driver)
	case DriverDeployCommand:
		s.reconcileVirtualizerLoad(ctx, load, driver, state)
	}
}

// reconcileApplicationLoad makes the canonical application service Loads the
// entry point for application runtime reconciliation. The application
// controller remains responsible for dependency ordering, network, storage,
// and engine-specific container operations; it is no longer a parallel
// desired-state loop.
func (s *Supervisor) reconcileApplicationLoad(ctx context.Context, load Manifest, state State) {
	record, err := s.store.GetPocketRuntime(load.ApplicationID)
	if err != nil {
		s.store.SetStatus(load.ID, StatusUnsupported, "application for Load is unavailable")
		return
	}
	if state.DesiredStatus == StatusStopped {
		if record.Desired != PocketStopped {
			_, _ = s.store.SetPocketDesired(load.ApplicationID, PocketStopped)
		}
		if record.Status != PocketStopped && len(record.Loads) > 0 {
			if _, stopErr := s.pocketController.Down(ctx, load.ApplicationID); stopErr != nil {
				s.store.SetStatus(load.ID, StatusFailed, "stop application Load: "+stopErr.Error())
				return
			}
		}
		_ = s.store.ReplacePocketLoads(load.ApplicationID, nil)
		return
	}

	if record.Desired != PocketRunning {
		if _, err := s.store.SetPocketDesired(load.ApplicationID, PocketRunning); err != nil {
			s.store.SetStatus(load.ID, StatusFailed, "set application desired state: "+err.Error())
			return
		}
	}
	if record.Status != PocketRunning {
		if _, err := s.pocketController.Up(ctx, load.ApplicationID); err != nil {
			s.store.SetStatus(load.ID, StatusFailed, "start application Load: "+err.Error())
			return
		}
		record, _ = s.store.GetPocketRuntime(load.ApplicationID)
	}
	if err := s.store.ReplacePocketLoads(load.ApplicationID, record.Loads); err != nil {
		s.store.SetStatus(load.ID, StatusFailed, "observe application Load: "+err.Error())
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
	binary := strings.TrimSpace(driver.PackageBinary)
	if binary == "" {
		binary = packageName
	}
	adapter := s.packageAdapter
	if adapter == nil {
		adapter = HostPackageAdapter{}
	}
	installed, err := adapter.Verify(ctx, packageName, binary)
	if err != nil {
		s.store.SetStatus(load.ID, StatusFailed, fmt.Sprintf("verify package %s: %v", packageName, err))
		return
	}
	if installed {
		s.store.SetStatus(load.ID, StatusInstalled, fmt.Sprintf("package %s is installed", packageName))
		return
	}
	if strings.EqualFold(strings.TrimSpace(driver.PackageApproval), "approved") {
		if err := adapter.Install(ctx, packageName); err != nil {
			s.store.SetStatus(load.ID, StatusFailed, fmt.Sprintf("install package %s: %v", packageName, err))
			return
		}
		installed, err = adapter.Verify(ctx, packageName, binary)
		if err != nil {
			s.store.SetStatus(load.ID, StatusFailed, fmt.Sprintf("verify installed package %s: %v", packageName, err))
			return
		}
		if !installed {
			s.store.SetStatus(load.ID, StatusFailed, fmt.Sprintf("package %s installation completed but binary %s is unavailable", packageName, binary))
			return
		}
		s.store.SetStatus(load.ID, StatusInstalled, fmt.Sprintf("package %s installed", packageName))
		return
	}
	s.store.SetStatus(load.ID, StatusApprovalRequired, fmt.Sprintf("package %s requires explicit installation approval", packageName))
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

	record, err := s.pocketController.Observe(ctx, load.ID)
	if err == nil && record.Status == PocketRunning {
		s.observeHealth(ctx, load, driver, state, func() {
			if _, downErr := s.pocketController.Down(ctx, load.ID); downErr != nil {
				s.store.AppendLog(load.ID, "stop unhealthy managed OCI load: %v", downErr)
			}
		})
		return
	}
	if err != nil {
		if !errors.Is(err, ErrPocketNotFound) {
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
