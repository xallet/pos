package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
)

const defaultReconcileInterval = 10 * time.Second

const defaultOrphanSweepInterval = 30 * time.Second

// Runtime reconciliation is bounded so one slow Package, health probe, or
// engine call cannot serialize every Load on a headless host. The supervisor
// still owns one reconciliation pass at a time; only independent runtime
// Loads within that pass are processed concurrently.
const defaultRuntimeReconcileConcurrency = 4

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
	_ = s.refreshLocalComputerInventory(ctx)
	if control := s.store.ControlPlane(); control != nil {
		// The coordinator turns stale peer observations into durable entity
		// state. Local-only hosts do the same; multi-host entities without an
		// elected coordinator deliberately avoid competing monitors.
		_ = control.RefreshObservedComputerHealth()
		// Link attachment expiry is independent of the slower Computer inventory
		// monitor. Mark it on every reconciliation so a bound proxy Load
		// transitions to blocked promptly and the operator can see why.
		_, _, _ = control.MarkLocalStaleLinkContexts()
	}
	_ = s.store.MaterializePocketItems()
	for _, pocket := range s.store.ListPocketRecords() {
		if ctx.Err() != nil {
			return
		}
		probeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
		_ = s.reconcilePocketCoreItems(probeContext, pocket)
		cancel()
		probeContext, cancel = context.WithTimeout(ctx, 8*time.Second)
		_ = s.reconcilePocketComposition(probeContext, pocket)
		cancel()
		if control := s.store.ControlPlane(); control != nil {
			_ = control.RefreshDistributedRouteLeases(pocket.PocketID)
		}
		pocket, _ = s.store.GetPocketRecord(pocket.PocketID)
		probeContext, cancel = context.WithTimeout(ctx, 8*time.Second)
		_ = s.reconcilePocketOrganizer(probeContext, pocket)
		cancel()
	}
	// A deleted Pocket leaves no record to visit above. Prune independently of
	// the Pocket loop so a released/expired source lease always closes its
	// runtime-only listener, including after the last Pocket is removed.
	if control := s.store.ControlPlane(); control != nil && s.peerRouteGateway != nil {
		s.peerRouteGateway.Prune(control)
	}

	s.reconcileRuntimeLoads(ctx, s.store.ListRuntimeManifestsForHost(s.host))
	s.reconcileOrphans(ctx)
}

func (s *Supervisor) reconcileRuntimeLoads(ctx context.Context, loads []Manifest) {
	runBoundedManifestJobs(ctx, loads, defaultRuntimeReconcileConcurrency, func(ctx context.Context, load Manifest) {
		s.reconcileRuntimeLoad(ctx, load)
	})
}

func runBoundedManifestJobs(ctx context.Context, loads []Manifest, concurrency int, work func(context.Context, Manifest)) {
	if len(loads) == 0 || ctx.Err() != nil || work == nil {
		return
	}
	if concurrency < 1 {
		concurrency = 1
	}
	if concurrency > len(loads) {
		concurrency = len(loads)
	}
	jobs := make(chan Manifest)
	var workers sync.WaitGroup
	workers.Add(concurrency)
	for index := 0; index < concurrency; index++ {
		go func() {
			defer workers.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case load, ok := <-jobs:
					if !ok {
						return
					}
					work(ctx, load)
				}
			}
		}()
	}
	for _, load := range loads {
		select {
		case <-ctx.Done():
			close(jobs)
			workers.Wait()
			return
		case jobs <- load:
		}
	}
	close(jobs)
	workers.Wait()
}

func (s *Supervisor) reconcileRuntimeLoad(ctx context.Context, load Manifest) {
	if !s.organizerAllowsLoad(load) {
		s.publishLoadObservation(load.ID)
		return
	}
	if s.loadManagedByOrganizer(load) {
		s.publishLoadObservation(load.ID)
		return
	}
	driver, err := s.driverFor(load)
	if err != nil {
		return
	}
	probeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
	s.reconcileLoad(probeContext, load, driver)
	cancel()
	s.publishReconciledLoadState(load.ID)
}

const computerMonitorInterval = 30 * time.Second

// refreshLocalComputerInventory keeps the Computer monitor current as part of
// normal reconciliation. It is deliberately best-effort: a transient monitor
// failure must not prevent an already-known Pocket from reconciling.
func (s *Supervisor) refreshLocalComputerInventory(ctx context.Context) error {
	control := s.store.ControlPlane()
	if control == nil {
		return nil
	}
	now := s.now()
	if !s.lastComputerRefresh.IsZero() && now.Sub(s.lastComputerRefresh) < computerMonitorInterval {
		return nil
	}
	if _, err := control.PublishLocalRuntimeInventoryContext(ctx, s.engineInventory(ctx)); err != nil {
		return err
	}
	if _, err := control.ObserveLocalOCIResources(ctx, s.containerEngines); err != nil {
		return err
	}
	s.lastComputerRefresh = now
	return nil
}

// organizerAllowsLoad ensures the organizer Item selected by a live Item has
// applied its target state before Xallet starts that Item's Load.
func (s *Supervisor) organizerAllowsLoad(load Manifest) bool {
	pocketID := s.store.PocketIDForLoad(load.ID)
	if pocketID == "" {
		return true
	}
	pocket, ok := s.store.GetPocketRecord(pocketID)
	if !ok {
		return true
	}
	var item PocketItem
	for _, candidate := range pocket.Items {
		if containsPocketString(candidate.LoadIDs, load.ID) || candidate.ID == load.ServiceID {
			item = candidate
			break
		}
	}
	if item.Organizer == "" {
		return true
	}
	for _, organizer := range pocket.Items {
		if organizer.ID == item.Organizer && organizer.Kind == PocketItemOrganizer && organizer.OrganizerState != nil && organizer.OrganizerState.Status == StatusRunning {
			return true
		}
	}
	if state, exists := s.store.Get(load.ID); exists && state.DesiredStatus != StatusStopped && state.Status != StatusApprovalRequired {
		s.store.SetStatus(load.ID, StatusApprovalRequired, "organizer Item is not applied")
	}
	return false
}

func (s *Supervisor) loadManagedByOrganizer(load Manifest) bool {
	pocketID := s.store.PocketIDForLoad(load.ID)
	if pocketID == "" {
		return false
	}
	pocket, ok := s.store.GetPocketRecord(pocketID)
	if !ok {
		return false
	}
	for _, item := range pocket.Items {
		if containsPocketString(item.LoadIDs, load.ID) {
			return item.Organizer != ""
		}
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
	if provisioningRunner(driver.Kind) {
		if state.DesiredStatus == StatusRunning {
			s.store.SetStatus(load.ID, StatusUnsupported, provisioningRunnerMessage(driver.Kind))
		}
		return
	}
	if err := s.validateRunnerImplementation(driver); err != nil {
		s.store.SetStatus(load.ID, StatusUnsupported, err.Error())
		return
	}
	if state.DesiredStatus == "" {
		state.DesiredStatus = StatusStopped
	}
	if state.DesiredStatus == StatusRunning && !s.reconcileLoadDependencies(load) {
		return
	}

	switch driver.Kind {
	case DriverProcess:
		if strings.TrimSpace(driver.Package) != "" {
			s.reconcileWorkerPackage(ctx, load, driver, state)
			return
		}
		if !managesLongRunningProcess(driver) {
			return
		}
		if !s.allowProcessFallback.Load() {
			s.store.SetStatus(load.ID, StatusUnsupported, "Worker Package is not selected for long-running process")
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
	case DriverDeployCommand:
		s.reconcileVirtualizerLoad(ctx, load, driver, state)
	case DriverLinkContext:
		s.reconcileLinkContextLoad(load)
	}
}

func (s *Supervisor) reconcileLoadDependencies(load Manifest) bool {
	pocketID, item, found := s.store.loadPocketContext(load.ID)
	if !found || pocketID == "" || load.ItemID == "" {
		return true
	}
	if pocket, found := s.store.GetPocketRecord(pocketID); found {
		if ready, message := pocketItemCoreUsesReady(pocket, item); !ready {
			s.store.SetStatus(load.ID, StatusBlocked, message)
			return false
		}
	}
	control := s.store.ControlPlane()
	if control == nil {
		return true
	}
	available, message := control.RequiredBuildersAvailable(pocketID, load.ItemID)
	if !available {
		if message == "" {
			message = "required Computer Package is unavailable"
		}
		s.store.SetStatus(load.ID, StatusBlocked, message)
		return false
	}
	if item.Kind != PocketItemContainer {
		if item.Kind != PocketItemVirtualizer {
			return true
		}
		driver, err := s.driverFor(load)
		if err != nil || driver == nil || driver.Kind != DriverVirtualMachine {
			return true
		}
		virtualizer, resolveErr := control.ResolveLocalVirtualizerRuntime(driver.Hypervisor)
		if resolveErr != nil {
			_, _ = s.store.SetPocketItemVirtualizerRuntime(pocketID, item.ID, PocketVirtualizerRuntime{
				Status: string(StatusBlocked), Message: "virtualizer execution is blocked: " + resolveErr.Error(), Hypervisor: string(driver.Hypervisor),
			})
			s.store.SetStatus(load.ID, StatusBlocked, "virtualizer execution is blocked: "+resolveErr.Error())
			return false
		}
		_, _ = s.store.SetPocketItemVirtualizerRuntime(pocketID, item.ID, virtualizer)
		return true
	}
	if item.Runtime == nil || item.Runtime.Container == nil {
		s.store.SetStatus(load.ID, StatusBlocked, "container execution foundation is unresolved")
		return false
	}
	container := item.Runtime.Container
	if container.Status != "ready" {
		message := container.Message
		if message == "" {
			message = "container execution foundation is unavailable"
		}
		status := StatusBlocked
		if container.Status == string(StatusApprovalRequired) {
			status = StatusApprovalRequired
		}
		s.store.SetStatus(load.ID, status, message)
		return false
	}
	return true
}

// reconcileLinkContextLoad observes the consented binding rather than
// starting a Link Package. Losing the Link context is blocked, not failed.
func (s *Supervisor) reconcileLinkContextLoad(load Manifest) {
	state, ok := s.store.Get(load.ID)
	if !ok {
		return
	}
	if state.DesiredStatus == StatusStopped {
		s.store.SetStatus(load.ID, StatusStopped, "Link proxy Load stopped")
		return
	}
	pocketID := s.store.PocketIDForLoad(load.ID)
	if pocketID == "" || load.ItemID == "" {
		s.store.SetStatus(load.ID, StatusBlocked, "Link proxy Load has no Pocket Item binding")
		return
	}
	control := s.store.ControlPlane()
	if control == nil {
		s.store.SetStatus(load.ID, StatusBlocked, "Link binding control plane is unavailable")
		return
	}
	binding, found, err := control.GetLinkBinding(pocketID, load.ItemID)
	if err != nil || !found || binding.Status == LinkBindingReleased || binding.Status == LinkBindingRejected {
		s.store.SetStatus(load.ID, StatusBlocked, "Link context binding is required")
		return
	}
	if binding.Status == LinkBindingPending {
		s.store.SetStatus(load.ID, StatusApprovalRequired, "Link context binding awaits approval")
		return
	}
	if !control.LinkBindingHealthy(binding) {
		s.store.SetStatus(load.ID, StatusBlocked, "bound Link context is unavailable")
		return
	}
	if state.Status != StatusRunning {
		s.store.SetStatus(load.ID, StatusStarting, "starting Link context proxy")
	}
	s.store.SetStatus(load.ID, StatusRunning, "Link context proxy connected")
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
		s.observeVirtualMachineGuest(load, driver, StatusRunning)
		s.observeVMGuestHealth(ctx, load.ID, driver)
		return
	}
	decision, err := packagekernel.ReconcileWorker(s.workerReconciliationInput(load, state, false))
	if err != nil {
		s.store.SetStatus(load.ID, StatusFailed, "invalid Worker recovery state")
		return
	}
	if decision.Action == packagekernel.WorkerReconcileWait {
		return
	}
	if decision.Action == packagekernel.WorkerReconcileFail {
		s.store.SetStatus(load.ID, StatusFailed, decision.Message)
		return
	}
	if decision.Action != packagekernel.WorkerReconcileStart && decision.Action != packagekernel.WorkerReconcileRestart {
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
		decision, err := packagekernel.ReconcileWorker(s.workerReconciliationInput(load, state, false))
		if err != nil {
			s.store.SetStatus(load.ID, StatusFailed, "invalid Worker recovery state")
			return
		}
		if decision.Action == packagekernel.WorkerReconcileWait {
			return
		}
		if decision.Action == packagekernel.WorkerReconcileFail {
			s.store.SetStatus(load.ID, StatusFailed, decision.Message)
			return
		}
		if decision.Action != packagekernel.WorkerReconcileStart && decision.Action != packagekernel.WorkerReconcileRestart {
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
	decision, decisionErr := packagekernel.ReconcileWorker(s.workerReconciliationInput(load, state, false))
	if decisionErr != nil {
		s.store.SetStatus(load.ID, StatusFailed, "invalid Worker recovery state")
		return
	}
	if decision.Action == packagekernel.WorkerReconcileWait {
		return
	}
	if decision.Action == packagekernel.WorkerReconcileFail {
		s.store.SetStatus(load.ID, StatusFailed, decision.Message)
		return
	}
	if decision.Action != packagekernel.WorkerReconcileStart && decision.Action != packagekernel.WorkerReconcileRestart {
		return
	}
	if _, startErr := s.startOCILoad(ctx, load, driver); startErr != nil {
		if errors.Is(startErr, ErrOCIExecutionBlocked) {
			return
		}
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
	decision, decisionErr := packagekernel.ReconcileWorker(s.workerReconciliationInput(load, updated, true))
	if decisionErr != nil {
		s.store.SetStatus(load.ID, StatusFailed, "invalid Worker recovery state")
		return
	}
	if decision.Action == packagekernel.WorkerReconcileFail {
		stop()
		s.store.SetStatus(load.ID, StatusFailed, decision.Message)
		return
	}
	if decision.Action != packagekernel.WorkerReconcileRestart {
		return
	}
	stop()
	s.scheduleRestart(load, "load unhealthy: "+result.Message)
}

func (s *Supervisor) workerReconciliationInput(load Manifest, state State, running bool) packagekernel.WorkerReconciliationInput {
	return packagekernel.WorkerReconciliationInput{
		DesiredStatus:             string(state.DesiredStatus),
		Running:                   running,
		// A starting state is only an in-flight launch when the caller has
		// not confirmed the Worker is running. Native process reconciliation
		// also uses starting while an already-launched process awaits health.
		Starting:                  state.Status == StatusStarting && !running,
		HealthConfigured:          load.Health != nil,
		Healthy:                   state.Health.Status == HealthHealthy,
		ConsecutiveHealthFailures: state.Health.ConsecutiveFailures,
		RestartAttempts:           state.Reconcile.RestartAttempts,
		NextRestartAt:             state.Reconcile.NextRestartAt,
		Restart:                   packagekernel.RestartPolicy(load.Restart),
		Now:                       s.now(),
	}
}

func (s *Supervisor) workerExitReconciliationInput(load Manifest, state State, termination packagekernel.WorkerTermination) packagekernel.WorkerReconciliationInput {
	input := s.workerReconciliationInput(load, state, false)
	// This helper is called after an invocation or native process has
	// terminated (including a failed launch). The persisted starting status
	// must not turn that terminal observation into an in-progress wait.
	input.Starting = false
	input.Termination = termination
	return input
}

func (s *Supervisor) restartDue(state State) bool {
	return packagekernel.RestartDue(state.Reconcile.NextRestartAt, s.now())
}

func processStableFor(state State, now time.Time, duration time.Duration) bool {
	return state.Process == nil || now.Sub(state.Process.StartedAt) >= duration
}
