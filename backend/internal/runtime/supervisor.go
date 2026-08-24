package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

var ErrUnsupportedDriver = errors.New("unsupported load driver")

type Runner interface {
	Run(ctx context.Context, dir string, environment map[string]string, name string, args ...string) ([]byte, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, dir string, environment map[string]string, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = mergedEnvironment(environment)
	return cmd.CombinedOutput()
}

type Supervisor struct {
	root                  string
	host                  HostKind
	store                 *Store
	runner                Runner
	processManager        ProcessManager
	healthProber          HealthProber
	engines               *EngineRegistry
	containerEngines      *ContainerEngineRegistry
	packageAdapter        PackageAdapter
	virtualizers          *VirtualizerAdapterRegistry
	plugins               *PluginRegistry
	pocketController      *PocketController
	peerRouteGateway      *PeerRouteGateway
	endpointAdvertiseHost string
	guestEnrollmentURL    string
	guestEnrollmentMu     sync.RWMutex
	planner               PocketPlanner
	processMu             sync.Mutex
	intentionalStops      map[string]bool
	reconcileMu           sync.Mutex
	reconcileWake         chan struct{}
	vmMu                  sync.Mutex
	driveMountMu          sync.Mutex
	processes             map[string]ManagedProcess
	virtualMachines       map[string]VirtualMachine
	driveMounts           map[string]ManagedProcess
	vmManagers            map[VMHypervisor]VirtualMachineManager
	now                   func() time.Time
	lastOrphanSweep       time.Time
	lastComputerRefresh   time.Time
}

func NewSupervisor(root string, host HostKind, store *Store, runner Runner) *Supervisor {
	if runner == nil {
		runner = ExecRunner{}
	}
	supervisor := &Supervisor{
		root:                  root,
		host:                  host,
		store:                 store,
		runner:                runner,
		processManager:        ExecProcessManager{},
		healthProber:          NewDefaultHealthProber(runner),
		reconcileWake:         make(chan struct{}, 1),
		processes:             map[string]ManagedProcess{},
		intentionalStops:      map[string]bool{},
		virtualMachines:       map[string]VirtualMachine{},
		driveMounts:           map[string]ManagedProcess{},
		now:                   func() time.Time { return time.Now().UTC() },
		endpointAdvertiseHost: "127.0.0.1",
	}
	supervisor.engines = NewEngineRegistry()
	supervisor.containerEngines = NewContainerEngineRegistry()
	supervisor.vmManagers = map[VMHypervisor]VirtualMachineManager{
		HypervisorQEMU: NewQEMUManager(nil),
	}
	supervisor.pocketController = NewPocketController(store, supervisor.containerEngines)
	supervisor.peerRouteGateway = NewPeerRouteGateway()
	supervisor.pocketController.SetRoot(root)
	supervisor.packageAdapter = HostPackageAdapter{}
	supervisor.virtualizers = NewVirtualizerAdapterRegistry()
	supervisor.plugins = NewPluginRegistry()
	return supervisor
}

func (s *Supervisor) SetEndpointAdvertiseHost(host string) {
	host = strings.TrimSpace(host)
	if host != "" {
		s.endpointAdvertiseHost = host
	}
}

// SetGuestEnrollmentURL supplies the parent control URL used only while
// launching a virtualized guest. It is not a workload setting and is never
// copied into a registry manifest.
func (s *Supervisor) SetGuestEnrollmentURL(value string) {
	s.guestEnrollmentMu.Lock()
	s.guestEnrollmentURL = strings.TrimRight(strings.TrimSpace(value), "/")
	s.guestEnrollmentMu.Unlock()
}

func (s *Supervisor) SetDesired(load Manifest, desired LoadStatus) (State, error) {
	if desired != StatusRunning && desired != StatusStopped {
		return State{}, fmt.Errorf("desired status must be running or stopped")
	}
	if _, err := s.driverFor(load); err != nil {
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	state := s.store.SetDesiredStatus(load.ID, desired)
	state = s.store.SetStatus(
		load.ID,
		state.Status,
		fmt.Sprintf("desired state is %s; awaiting reconciliation", desired),
	)
	select {
	case s.reconcileWake <- struct{}{}:
	default:
	}
	return state, nil
}

func (s *Supervisor) WakeReconciler() {
	select {
	case s.reconcileWake <- struct{}{}:
	default:
	}
}

// ReconcilePocket runs the canonical Item → Load reconciliation for one
// Pocket. It is used by synchronous API actions so start/stop/restart have the
// same behavior as the background supervisor loop.
func (s *Supervisor) ReconcilePocket(ctx context.Context, pocketID string) error {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	pocket, ok := s.store.GetPocketRecord(pocketID)
	if !ok {
		return fmt.Errorf("pocket %s not found", pocketID)
	}
	if err := s.reconcilePocketCoreItems(ctx, pocket); err != nil {
		return err
	}
	pocket, _ = s.store.GetPocketRecord(pocketID)
	if err := s.reconcilePocketComposition(ctx, pocket); err != nil {
		return err
	}
	if control := s.store.ControlPlane(); control != nil {
		if err := control.RefreshDistributedRouteLeases(pocket.PocketID); err != nil {
			return err
		}
		if s.peerRouteGateway != nil {
			s.peerRouteGateway.Prune(control)
		}
	}
	pocket, _ = s.store.GetPocketRecord(pocketID)
	if err := s.reconcilePocketOrganizer(ctx, pocket); err != nil {
		return err
	}
	view, ok := s.store.GetPocketView(pocketID)
	if !ok {
		return fmt.Errorf("pocket %s not found", pocketID)
	}
	for _, loadView := range view.Loads {
		load, ok := s.store.GetRuntimeManifest(loadView.LoadID)
		if !ok {
			continue
		}
		if !s.organizerAllowsLoad(load) {
			s.publishLoadObservation(load.ID)
			continue
		}
		if s.loadManagedByOrganizer(load) {
			s.publishLoadObservation(load.ID)
			continue
		}
		driver, err := s.driverFor(load)
		if err != nil {
			continue
		}
		probeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
		s.reconcileLoad(probeContext, load, driver)
		cancel()
		s.publishReconciledLoadState(load.ID)
	}
	return nil
}

// publishReconciledLoadState keeps an immediate Pocket action and the periodic
// supervisor loop on one observation path. A successful synchronous start,
// stop, or Browser Use binding transition must be visible to the Computer
// monitor immediately; waiting for the next global pass creates a misleading
// gap between the Pocket response and operator state.
func (s *Supervisor) publishReconciledLoadState(loadID string) {
	state, ok := s.publishLoadObservation(loadID)
	if !ok {
		return
	}
	control := s.store.ControlPlane()
	if control == nil {
		return
	}
	if state.DesiredStatus == StatusRunning {
		_, _, _ = control.AcquireLoadLease(loadID)
	} else if state.Status == StatusStopped {
		_ = control.ReleaseLoadLease(loadID)
	}
}

func (s *Supervisor) publishLoadObservation(loadID string) (State, bool) {
	control := s.store.ControlPlane()
	if control == nil {
		return State{}, false
	}
	state, ok := s.store.Get(loadID)
	if !ok {
		return State{}, false
	}
	_, _, _ = control.PublishLocalLoadObservation(state)
	return state, true
}

func (s *Supervisor) reconcilePocketCoreItems(ctx context.Context, pocket PocketRecord) error {
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return err
	}
	availability := pocketCoreComputerAvailability{}
	if control := s.store.ControlPlane(); control != nil {
		availability.ControlPlaneAvailable = true
		if inventory, inventoryErr := control.GetHostRuntimeInventory(identity.NodeID); inventoryErr == nil {
			// A remembered engine or display report is not a usable execution
			// foundation after its Computer inventory has gone stale. Preserve
			// the distinction so a Pocket blocks safely instead of trying to
			// operate against an unverified local runtime.
			availability.InventoryAvailable = inventory.Computer.Health.InventoryFresh
			availability.InventoryStale = !inventory.Computer.Health.InventoryFresh
			availability.Display = inventory.DisplayProbe
			availability.OCIAvailable = availability.InventoryAvailable && computerHasReadyOCIRuntime(inventory)
			for _, pkg := range inventory.Packages {
				if pkg.SourceKind == "virtualization" && packageHasRole(pkg, PackageRoleManager) {
					availability.VirtualizerAvailable = true
					break
				}
			}
		}
	}
	for _, item := range pocket.Items {
		if !isPocketCoreItemKind(item.Kind) {
			continue
		}
		state := pocketCoreItemState(item, identity.NodeID, availability, s.now())
		if item.Kind == PocketItemStorage && item.Driver == "external" {
			state = s.reconcileExternalStorageCore(ctx, pocket, item, state)
		}
		if _, err := s.store.SetPocketItemState(pocket.PocketID, item.ID, state); err != nil {
			return err
		}
	}
	return nil
}

// externalStorageProviderIntent is the deliberately small contract passed to
// a storage plugin. The provider owns credentials and native storage details;
// Xallet sends only portable Pocket intent and receives only readiness.
type externalStorageProviderIntent struct {
	PocketID  string `json:"pocketId"`
	ItemID    string `json:"itemId"`
	Provider  string `json:"provider"`
	Reference string `json:"reference"`
	Access    string `json:"access,omitempty"`
	Lifecycle string `json:"lifecycle,omitempty"`
}

// reconcileExternalStorageCore lets an installed storage plugin attest that a
// declared provider binding is usable. This is observe-only: creating,
// deleting, exporting, or mounting provider storage belongs to an explicit
// provider workflow, never normal Pocket reconciliation.
func (s *Supervisor) reconcileExternalStorageCore(ctx context.Context, pocket PocketRecord, item PocketItem, state PocketItemState) PocketItemState {
	plugin, message := s.storageProviderPlugin(item)
	if plugin == nil {
		state.Status, state.Message = string(StatusBlocked), message
		return state
	}
	invoker, ok := plugin.(PluginInvoker)
	if !ok {
		state.Status = string(StatusBlocked)
		state.Message = "external XSI storage provider " + item.Provider + " does not support readiness observation"
		return state
	}
	intent, err := json.Marshal(externalStorageProviderIntent{
		PocketID: pocket.PocketID, ItemID: item.ID, Provider: item.Provider,
		Reference: item.Reference, Access: item.Access, Lifecycle: item.Lifecycle,
	})
	if err != nil {
		state.Status = string(StatusBlocked)
		state.Message = "external XSI storage binding intent cannot be encoded"
		return state
	}
	observeContext, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	result, err := invoker.Invoke(observeContext, PluginInvocation{
		Operation: pluginprotocol.OperationObserve,
		Kind:      pluginprotocol.KindStorage,
		Load: Manifest{
			ID:            "storage:" + pocket.PocketID + ":" + item.ID,
			ApplicationID: pocket.ApplicationID,
			ItemID:        item.ID,
		},
		Driver:   &Driver{Kind: DriverDeployCommand, Provider: item.Provider, Component: item.Component},
		PocketID: pocket.PocketID,
		ItemID:   item.ID,
		Intent:   intent,
	})
	if err != nil || !externalStorageProviderReady(result.Status) {
		state.Status = string(StatusBlocked)
		state.Message = "external XSI storage provider " + item.Provider + " is unavailable"
		return state
	}
	state.Status = "ready"
	state.Message = "external XSI storage provider " + item.Provider + " binding is available"
	return state
}

func (s *Supervisor) storageProviderPlugin(item PocketItem) (Plugin, string) {
	if s.plugins == nil {
		return nil, "external XSI storage provider " + item.Provider + " is declared but no provider binding adapter is installed"
	}
	var plugin Plugin
	var found bool
	if item.Plugin != nil && strings.TrimSpace(item.Plugin.Source) != "" {
		plugin, found = s.plugins.GetVersion(item.Plugin.Source, item.Plugin.Version)
	} else {
		plugin, found = s.plugins.Get(item.Provider)
	}
	if !found || plugin == nil {
		return nil, "external XSI storage provider " + item.Provider + " is declared but no provider binding adapter is installed"
	}
	descriptor := plugin.Descriptor()
	if !containsPluginKind(descriptor.Kinds, pluginprotocol.KindStorage) || !containsPluginCapability(descriptor.Capabilities, pluginprotocol.OperationObserve) {
		return nil, "external XSI storage provider " + item.Provider + " has no storage readiness adapter"
	}
	return plugin, ""
}

func externalStorageProviderReady(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "ready", "running", "available":
		return true
	default:
		return false
	}
}

type pocketCoreComputerAvailability struct {
	ControlPlaneAvailable bool
	InventoryAvailable    bool
	InventoryStale        bool
	Display               HostRuntimeDisplay
	OCIAvailable          bool
	VirtualizerAvailable  bool
}

func computerHasReadyOCIRuntime(inventory HostRuntimeInventory) bool {
	for _, engine := range inventory.Engines {
		if engineReadyForPlacement(engine) {
			return true
		}
	}
	return false
}

// pocketCoreItemState is deliberately privacy-safe. It tells an operator
// which Computer currently owns a Core foundation and its XNI/XSI contract,
// but never leaks host paths, engine-native network IDs, or volume names.
func pocketCoreItemState(item PocketItem, computerNodeID string, availability pocketCoreComputerAvailability, observedAt time.Time) PocketItemState {
	state := PocketItemState{
		Status:         "ready",
		ComputerNodeID: computerNodeID,
		Scope:          item.Scope,
		Driver:         item.Driver,
		Placement:      item.Placement,
		UpdatedAt:      observedAt,
	}
	switch item.Kind {
	case PocketItemNetwork:
		if item.Scope == "engine-local" && availability.ControlPlaneAvailable && (!availability.InventoryAvailable || !availability.OCIAvailable) {
			state.Status = string(StatusBlocked)
			if availability.InventoryStale {
				state.Message = "Computer inventory is stale; engine-local network core cannot be resolved"
			} else {
				state.Message = "Computer has no healthy OCI runtime for the engine-local network core"
			}
		} else {
			state.Message = "XNI " + item.Scope + " network core is available on this Computer"
		}
	case PocketItemStorage:
		if item.Driver == "external" {
			state.Status = string(StatusBlocked)
			state.Message = "external XSI storage provider " + item.Provider + " is declared but no provider binding adapter is installed"
		} else if item.Driver == "engine-local" && availability.ControlPlaneAvailable && (!availability.InventoryAvailable || !availability.OCIAvailable) {
			state.Status = string(StatusBlocked)
			if availability.InventoryStale {
				state.Message = "Computer inventory is stale; engine-local storage core cannot be resolved"
			} else {
				state.Message = "Computer has no healthy OCI runtime for the engine-local storage core"
			}
		} else {
			state.Message = "XSI " + item.Driver + " " + item.Scope + " storage core is available on this Computer"
		}
	case PocketItemDisplay:
		state.Scope = ""
		state.Driver = ""
		switch item.Placement {
		case "host-native":
			if availability.InventoryAvailable && availability.Display.Native {
				state.Message = "host-native display core is available on this Computer"
			} else if availability.InventoryStale {
				state.Status, state.Message = string(StatusBlocked), "Computer inventory is stale; host-native display core cannot be resolved"
			} else {
				state.Status, state.Message = string(StatusBlocked), "Computer does not report an interactive native display"
			}
		case "host-x11":
			if availability.InventoryAvailable && availability.Display.X11.Available {
				state.Message = "host X11 display core is available on this Computer"
			} else if availability.InventoryStale {
				state.Status, state.Message = string(StatusBlocked), "Computer inventory is stale; host X11 display core cannot be resolved"
			} else {
				state.Status, state.Message = string(StatusBlocked), "Computer does not report an available local X11 display"
			}
		case "oci-x11", "oci-wayland":
			if availability.InventoryAvailable && availability.OCIAvailable {
				state.Message = "OCI display core can be provisioned on this Computer"
			} else if availability.InventoryStale {
				state.Status, state.Message = string(StatusBlocked), "Computer inventory is stale; OCI display core cannot be resolved"
			} else {
				state.Status, state.Message = string(StatusBlocked), "Computer has no healthy OCI runtime for the display core"
			}
		case "virtualizer":
			if availability.InventoryAvailable && availability.VirtualizerAvailable {
				state.Message = "virtualizer display core can be attached on this Computer"
			} else if availability.InventoryStale {
				state.Status, state.Message = string(StatusBlocked), "Computer inventory is stale; virtualizer display core cannot be resolved"
			} else {
				state.Status, state.Message = string(StatusBlocked), "Computer has no observed virtualizer Manager for the display core"
			}
		default:
			state.Status, state.Message = string(StatusBlocked), "display core placement is unsupported"
		}
	default:
		state.Message = string(item.Kind) + " core Item is declared"
	}
	return state
}

// pocketItemCoreUsesReady makes Core State an execution prerequisite. This is
// intentionally typed by the Item's declared uses, so an unrelated blocked
// display on the same Pocket does not prevent a worker that does not consume
// it from running.
func pocketItemCoreUsesReady(pocket PocketRecord, item PocketItem) (bool, string) {
	references := append([]string(nil), item.Uses.Network, item.Uses.Display)
	for _, storage := range item.Uses.Storage {
		references = append(references, storage.Ref)
	}
	for _, reference := range uniqueSortedStrings(references) {
		for _, core := range pocket.Items {
			if core.ID != reference || !isPocketCoreItemKind(core.Kind) {
				continue
			}
			if core.State == nil || core.State.Status != "ready" {
				message := "required " + string(core.Kind) + " Core " + reference + " is unavailable"
				if core.State != nil && core.State.Message != "" {
					message += ": " + core.State.Message
				}
				return false, message
			}
			break
		}
	}
	return true, ""
}

// ReconcileApplication routes application lifecycle actions through its
// canonical application Pockets instead of calling the application controller
// directly from the HTTP surface.
func (s *Supervisor) ReconcileApplication(ctx context.Context, applicationID string) (PocketRuntimeRecord, error) {
	record, err := s.store.GetPocketRuntime(applicationID)
	if err != nil {
		return PocketRuntimeRecord{}, err
	}
	for _, pocket := range record.Plan.Pockets {
		if err := s.ReconcilePocket(ctx, pocket.PocketID); err != nil {
			return record, err
		}
	}
	return s.store.GetPocketRuntime(applicationID)
}

func (s *Supervisor) SetProcessManager(manager ProcessManager) {
	if manager == nil {
		manager = ExecProcessManager{}
	}
	s.processMu.Lock()
	s.processManager = manager
	s.processMu.Unlock()
}

func (s *Supervisor) SetHealthProber(prober HealthProber) {
	if prober == nil {
		prober = NewDefaultHealthProber(s.runner)
	}
	s.reconcileMu.Lock()
	s.healthProber = prober
	s.reconcileMu.Unlock()
}

// SetPackageAdapter installs the host manager-backed provider used by Pocket
// setup.
// Verification is safe and always allowed; installation is performed only when
// the package setup approval is explicitly approved.
func (s *Supervisor) SetPackageAdapter(adapter PackageAdapter) {
	if adapter == nil {
		adapter = HostPackageAdapter{}
	}
	s.reconcileMu.Lock()
	s.packageAdapter = adapter
	s.reconcileMu.Unlock()
}

func (s *Supervisor) SetOCIRuntime(engines *EngineRegistry, containers *ContainerEngineRegistry) {
	if engines == nil {
		engines = NewEngineRegistry()
	}
	if containers == nil {
		containers = NewContainerEngineRegistry()
	}
	s.reconcileMu.Lock()
	s.engines = engines
	s.containerEngines = containers
	s.pocketController = NewPocketController(s.store, containers)
	s.pocketController.SetRoot(s.root)
	s.reconcileMu.Unlock()
}

func (s *Supervisor) Start(ctx context.Context, load Manifest) (State, error) {
	s.store.ResetRestart(load.ID)

	driver, err := s.driverFor(load)
	if err != nil {
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	if driver.Kind == DriverRemoteControl {
		state, _ := s.store.Get(load.ID)
		return state, fmt.Errorf("load is managed by organizer; update the Pocket Item instead")
	}
	s.store.SetDesiredStatus(load.ID, StatusRunning)
	if !s.reconcileLoadLayers(load) {
		state, _ := s.store.Get(load.ID)
		return state, nil
	}
	if !s.organizerAllowsLoad(load) {
		state, _ := s.store.Get(load.ID)
		return state, fmt.Errorf("organizer Item is not applied")
	}
	if load.ApplicationID != "" {
		state, _ := s.store.Get(load.ID)
		s.reconcileApplicationLoad(ctx, load, state)
		state, _ = s.store.Get(load.ID)
		return state, nil
	}
	if driver.Kind == DriverOCI || driver.Kind == DriverDevContainer {
		return s.startOCILoad(ctx, load, driver)
	}
	if driver.Kind == DriverProcess && managesLongRunningProcess(driver) {
		return s.startManagedProcess(load, driver)
	}
	if driver.Kind == DriverVirtualMachine {
		if isExternalVMHypervisor(driver.Hypervisor) {
			return s.runExternalVMCommand(ctx, load, driver)
		}
		return s.startVirtualMachine(ctx, load, driver)
	}
	if driver.Kind == DriverDeployCommand {
		return s.startVirtualizerLoad(ctx, load, driver)
	}
	if driver.Kind == DriverBrowserContext {
		s.reconcileBrowserContextLoad(load)
		state, _ := s.store.Get(load.ID)
		return state, nil
	}

	s.store.SetStatus(load.ID, StatusStarting, "starting load")
	out, err := s.runDriver(ctx, driver, "start")
	if len(out) > 0 {
		s.store.AppendLog(load.ID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(load.ID, "start failed: %v", err)
		if driver.Kind == DriverProcess {
			s.store.SetDesiredStatus(load.ID, StatusStopped)
		}
		return s.store.SetStatus(load.ID, StatusFailed, err.Error()), err
	}
	if driver.Kind == DriverProcess {
		s.store.SetDesiredStatus(load.ID, StatusStopped)
		return s.store.SetStatus(load.ID, StatusStopped, "one-shot process completed"), nil
	}
	if hasHealthProbe(load) {
		s.store.RecordHealth(load.ID, HealthStarting, "waiting for health probe")
		return s.store.SetStatus(load.ID, StatusStarting, "load started; waiting for health probe"), nil
	}
	return s.store.SetStatus(load.ID, StatusRunning, "load running"), nil
}

func (s *Supervisor) Stop(ctx context.Context, load Manifest) (State, error) {
	s.store.ResetRestart(load.ID)

	driver, err := s.driverFor(load)
	if err != nil {
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	if driver.Kind == DriverRemoteControl {
		state, _ := s.store.Get(load.ID)
		return state, fmt.Errorf("load is managed by organizer; update the Pocket Item instead")
	}
	s.store.SetDesiredStatus(load.ID, StatusStopped)
	if load.ApplicationID != "" {
		state, _ := s.store.Get(load.ID)
		s.reconcileApplicationLoad(ctx, load, state)
		state, _ = s.store.Get(load.ID)
		return state, nil
	}
	if driver.Kind == DriverProcess && managesLongRunningProcess(driver) {
		return s.stopManagedProcess(ctx, load.ID, driver)
	}
	if driver.Kind == DriverOCI || driver.Kind == DriverDevContainer {
		return s.stopOCILoad(ctx, load)
	}
	if driver.Kind == DriverVirtualMachine {
		if isExternalVMHypervisor(driver.Hypervisor) {
			// External hypervisors (deploy-command, utm) own their guest as a
			// one-shot command; there is no supervised process handle to stop.
			return s.runExternalVMStop(ctx, load, driver)
		}
		return s.stopVirtualMachine(ctx, load.ID, driver)
	}
	if driver.Kind == DriverDeployCommand {
		return s.stopVirtualizerLoad(ctx, load, driver)
	}
	if driver.Kind == DriverBrowserContext {
		return s.store.SetStatus(load.ID, StatusStopped, "browser proxy load stopped"), nil
	}
	if driver.Kind == DriverProcess {
		return s.store.SetStatus(load.ID, StatusStopped, "one-shot process is not running"), nil
	}

	s.store.SetStatus(load.ID, StatusStopping, "stopping load")
	out, err := s.runDriver(ctx, driver, "stop")
	if len(out) > 0 {
		s.store.AppendLog(load.ID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(load.ID, "stop failed: %v", err)
		return s.store.SetStatus(load.ID, StatusFailed, err.Error()), err
	}
	return s.store.SetStatus(load.ID, StatusStopped, "load stopped"), nil
}

func (s *Supervisor) Restart(ctx context.Context, load Manifest) (State, error) {
	s.store.ResetRestart(load.ID)

	if _, err := s.Stop(ctx, load); err != nil {
		state, _ := s.store.Get(load.ID)
		return state, err
	}
	return s.Start(ctx, load)
}

func (s *Supervisor) ReconcileProcesses() {
	for _, state := range s.store.List() {
		if state.Process == nil {
			continue
		}
		switch state.Status {
		case StatusStarting, StatusRunning, StatusStopping:
		default:
			continue
		}
		process, err := s.processManager.Find(state.Process.PID, state.Process.Identity)
		if err != nil || !process.Alive() {
			message := "managed process was not running when xalletd started"
			if err != nil {
				message += ": " + err.Error()
			}
			s.store.SetProcessExited(state.LoadID, StatusFailed, message, nil)
			continue
		}
		s.processMu.Lock()
		s.processes[state.LoadID] = process
		s.processMu.Unlock()
		s.store.SetStatus(state.LoadID, StatusRunning, "managed process recovered after xalletd restart")
	}
}

func (s *Supervisor) ReconcileVirtualMachines() {
	for _, state := range s.store.List() {
		if state.VirtualMachine == nil || state.VirtualMachine.Process == nil {
			continue
		}
		switch state.Status {
		case StatusStarting, StatusRunning, StatusStopping:
		default:
			continue
		}
		process, err := s.processManager.Find(state.VirtualMachine.Process.PID, state.VirtualMachine.Process.Identity)
		if err != nil || !process.Alive() {
			message := "virtual machine was not running when xalletd started"
			if err != nil {
				message += ": " + err.Error()
			}
			s.store.SetVirtualMachineExited(state.LoadID, StatusFailed, message, nil)
			continue
		}
		s.vmMu.Lock()
		s.virtualMachines[state.LoadID] = &qemuVirtualMachine{inner: process}
		s.vmMu.Unlock()
		s.store.SetStatus(state.LoadID, StatusRunning, "virtual machine recovered after xalletd restart")
	}
}

func (s *Supervisor) driverFor(load Manifest) (*Driver, error) {
	target, ok := load.Hosts[s.host]
	if !ok || !target.Enabled || target.Driver == nil {
		return nil, fmt.Errorf("%w: %s cannot run on %s", ErrUnsupportedDriver, load.ID, s.host)
	}
	if target.Driver.Kind == DriverKind("package") {
		return nil, fmt.Errorf("%w: package installation belongs to an Organizer Item", ErrUnsupportedDriver)
	}
	return target.Driver, nil
}

func (s *Supervisor) runDriver(ctx context.Context, driver *Driver, action string) (string, error) {
	switch driver.Kind {
	case DriverProcess:
		return s.runProcess(ctx, driver, action)
	default:
		return "", fmt.Errorf("%w: %s", ErrUnsupportedDriver, driver.Kind)
	}
}

func (s *Supervisor) runProcess(ctx context.Context, driver *Driver, action string) (string, error) {
	if action == "stop" {
		return "", errors.New("one-shot processes do not support stop")
	}
	if driver.Command == "" {
		return "", errors.New("process driver command is required")
	}
	dir := s.root
	if driver.CWD != "" {
		dir = filepath.Join(s.root, driver.CWD)
	}
	out, err := s.runner.Run(ctx, dir, driver.Environment, driver.Command, driver.Args...)
	return string(out), err
}

func managesLongRunningProcess(driver *Driver) bool {
	return driver.Detached || driver.Action == "start"
}

func (s *Supervisor) startManagedProcess(load Manifest, driver *Driver) (State, error) {
	loadID := load.ID
	if strings.TrimSpace(driver.Command) == "" {
		err := errors.New("process driver command is required")
		return s.store.SetStatus(loadID, StatusFailed, err.Error()), err
	}

	if process := s.lookupManagedProcess(loadID); process != nil && process.Alive() {
		return s.store.SetStatus(loadID, StatusRunning, "managed process already running"), nil
	}

	s.store.SetStatus(loadID, StatusStarting, "starting managed process")
	stdout := newProcessLogWriter(s.store, loadID, "stdout")
	stderr := newProcessLogWriter(s.store, loadID, "stderr")
	directory := s.root
	if driver.CWD != "" {
		directory = filepath.Join(s.root, driver.CWD)
	}
	process, err := s.processManager.Start(ManagedProcessSpec{
		Directory:   directory,
		Command:     driver.Command,
		Args:        append([]string(nil), driver.Args...),
		Environment: mergedEnvironmentOverrides(cloneStringMap(driver.Environment), s.diskEnvironmentForLoad(loadID)),
		Stdout:      stdout,
		Stderr:      stderr,
	})
	if err != nil {
		s.store.AppendLog(loadID, "start failed: %v", err)
		return s.store.SetStatus(loadID, StatusFailed, err.Error()), err
	}

	s.processMu.Lock()
	s.processes[loadID] = process
	s.processMu.Unlock()
	command := append([]string{driver.Command}, driver.Args...)
	state := s.store.SetProcessStarted(loadID, process.PID(), process.Identity(), command)
	if hasHealthProbe(load) {
		s.store.RecordHealth(loadID, HealthStarting, "waiting for health probe")
		state = s.store.SetStatus(loadID, StatusStarting, "managed process started; waiting for health probe")
	}
	s.store.AppendLog(loadID, "managed process started with pid %d", process.PID())
	go s.monitorManagedProcess(load, process, stdout, stderr)
	return state, nil
}

func (s *Supervisor) stopManagedProcess(ctx context.Context, loadID string, driver *Driver) (State, error) {
	process := s.lookupManagedProcess(loadID)
	if process == nil || !process.Alive() {
		return s.store.SetProcessExited(loadID, StatusStopped, "managed process is not running", nil), nil
	}

	s.store.SetStatus(loadID, StatusStopping, "stopping managed process")
	s.markIntentionalProcessStop(loadID, process)
	timeout := 10 * time.Second
	if driver.TimeoutSeconds > 0 {
		timeout = time.Duration(driver.TimeoutSeconds) * time.Second
	}
	if err := process.Stop(ctx, timeout); err != nil {
		s.clearIntentionalProcessStop(loadID, process)
		s.store.AppendLog(loadID, "stop failed: %v", err)
		return s.store.SetStatus(loadID, StatusFailed, err.Error()), err
	}
	s.removeManagedProcess(loadID, process)
	s.store.AppendLog(loadID, "managed process stopped")
	return s.store.SetProcessExited(loadID, StatusStopped, "managed process stopped", nil), nil
}

func (s *Supervisor) lookupManagedProcess(loadID string) ManagedProcess {
	s.processMu.Lock()
	process := s.processes[loadID]
	s.processMu.Unlock()
	if process != nil {
		return process
	}
	state, ok := s.store.Get(loadID)
	if !ok || state.Process == nil || state.Process.PID <= 0 {
		return nil
	}
	process, err := s.processManager.Find(state.Process.PID, state.Process.Identity)
	if err != nil {
		return nil
	}
	s.processMu.Lock()
	s.processes[loadID] = process
	s.processMu.Unlock()
	return process
}

func (s *Supervisor) monitorManagedProcess(
	load Manifest,
	process ManagedProcess,
	stdout, stderr *processLogWriter,
) {
	loadID := load.ID
	err := process.Wait()
	stdout.Flush()
	stderr.Flush()
	if s.consumeIntentionalProcessStop(loadID, process) {
		// stopManagedProcess already recorded the intended transition. In
		// particular, a health-driven stop may be immediately followed by a
		// scheduled restart; the exit watcher must not overwrite that state as
		// an unexpected crash.
		s.removeManagedProcess(loadID, process)
		return
	}
	s.removeManagedProcess(loadID, process)
	exitCode := managedProcessExitCode(err)
	state, _ := s.store.Get(loadID)
	if state.Status == StatusStopping || state.Status == StatusStopped {
		s.store.SetProcessExited(loadID, StatusStopped, "managed process stopped", exitCode)
		return
	}
	if err != nil {
		s.store.AppendLog(loadID, "managed process exited: %v", err)
		s.store.SetProcessExited(loadID, StatusFailed, "managed process exited unexpectedly", exitCode)
		current, _ := s.store.Get(loadID)
		if state.DesiredStatus == StatusRunning && s.restartAllowed(load, current) {
			s.scheduleRestart(load, "managed process exited unexpectedly")
		}
		return
	}
	s.store.AppendLog(loadID, "managed process exited")
	s.store.SetProcessExited(loadID, StatusStopped, "managed process exited", exitCode)
	policy := effectiveRestartPolicy(load)
	current, _ := s.store.Get(loadID)
	if state.DesiredStatus == StatusRunning && policy.Mode == "always" && s.restartAllowed(load, current) {
		s.scheduleRestart(load, "managed process exited")
	} else {
		s.store.SetDesiredStatus(loadID, StatusStopped)
	}
}

func managedProcessStopKey(loadID string, process ManagedProcess) string {
	return fmt.Sprintf("%s\x00%d\x00%s", loadID, process.PID(), process.Identity())
}

func (s *Supervisor) markIntentionalProcessStop(loadID string, process ManagedProcess) {
	s.processMu.Lock()
	s.intentionalStops[managedProcessStopKey(loadID, process)] = true
	s.processMu.Unlock()
}

func (s *Supervisor) clearIntentionalProcessStop(loadID string, process ManagedProcess) {
	s.processMu.Lock()
	delete(s.intentionalStops, managedProcessStopKey(loadID, process))
	s.processMu.Unlock()
}

func (s *Supervisor) consumeIntentionalProcessStop(loadID string, process ManagedProcess) bool {
	key := managedProcessStopKey(loadID, process)
	s.processMu.Lock()
	marked := s.intentionalStops[key]
	delete(s.intentionalStops, key)
	s.processMu.Unlock()
	return marked
}

// SetVirtualMachineManagers replaces the registered hypervisor adapters. It is
// primarily used in tests to inject fake adapters.
func (s *Supervisor) SetVirtualMachineManagers(managers map[VMHypervisor]VirtualMachineManager) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	s.vmManagers = make(map[VMHypervisor]VirtualMachineManager, len(managers))
	for hypervisor, manager := range managers {
		s.vmManagers[hypervisor] = manager
	}
}

// ConfigureVMAdapters is the advanced-configuration switch for virtual machine
// backends. It rebuilds the available adapters to exactly the requested set so
// an operator can select qemu, vz, or an external hypervisor (deploy-command,
// utm) per host. Adapters unavailable in this build (vz outside darwin+cgo) are
// simply not registered, leaving the domain's requirement recorded by the
// reconciler as unsupported.
func (s *Supervisor) ConfigureVMAdapters(adapters ...VMHypervisor) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if len(adapters) == 0 {
		return
	}
	configured := make(map[VMHypervisor]VirtualMachineManager, len(adapters))
	for _, hypervisor := range adapters {
		if manager, ok := newVirtualMachineAdapter(hypervisor); ok {
			configured[hypervisor] = manager
		}
	}
	if len(configured) > 0 {
		s.vmManagers = configured
	}
}

// AvailableVMAdapters lists in-process adapters currently enabled on this host.
func (s *Supervisor) AvailableVMAdapters() []VMHypervisor {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	adapters := make([]VMHypervisor, 0, len(s.vmManagers))
	for hypervisor := range s.vmManagers {
		adapters = append(adapters, hypervisor)
	}
	sort.Slice(adapters, func(i, j int) bool { return adapters[i] < adapters[j] })
	return adapters
}

func (s *Supervisor) vmManagerFor(hypervisor VMHypervisor) (VirtualMachineManager, bool) {
	s.reconcileMu.Lock()
	manager, ok := s.vmManagers[hypervisor]
	s.reconcileMu.Unlock()
	return manager, ok
}

func (s *Supervisor) startVirtualMachine(ctx context.Context, load Manifest, driver *Driver) (State, error) {
	loadID := load.ID
	manager, ok := s.vmManagerFor(driver.Hypervisor)
	if !ok {
		err := fmt.Errorf("%w: %s hypervisor has no adapter on this host", ErrUnsupportedDriver, driver.Hypervisor)
		return s.store.SetStatus(loadID, StatusUnsupported, err.Error()), err
	}

	if machine := s.lookupVirtualMachine(loadID); machine != nil && machine.Alive() {
		return s.store.SetStatus(loadID, StatusRunning, "virtual machine already running"), nil
	}

	s.store.SetStatus(loadID, StatusStarting, "starting virtual machine")
	stdout := newProcessLogWriter(s.store, loadID, "stdout")
	stderr := newProcessLogWriter(s.store, loadID, "stderr")

	diskPath := ""
	if attached, ok := s.attachedDiskForLoad(loadID); ok {
		if attached.Placement == DiskDrive {
			// Drive-backed disks mount at a host path; a guest share adapter
			// (9p/virtiofs/WebDAV) is a later milestone. The guest boots the
			// driver-declared image and the mount point is injected as env.
			return s.store.SetStatus(loadID, StatusUnsupported,
				"drive-backed disk attach to a virtual-machine guest share is not yet supported"), ErrDiskUnsupported
		}
		// A managed disk backs this load; use its image directly instead of
		// provisioning a fresh per-load disk.
		diskPath = attached.HostPath
		if _, err := os.Stat(diskPath); err != nil {
			s.store.AppendLog(loadID, "attached disk image missing: %v", err)
			return s.store.SetStatus(loadID, StatusFailed, err.Error()), err
		}
	} else if driver.Disk != "" {
		path, _, diskErr := prepareVirtualMachineDisk(ctx, s.root, loadID, driver.Disk, vmDiskFormat(driver.Hypervisor), s.runner)
		if diskErr != nil {
			s.store.AppendLog(loadID, "provision disk failed: %v", diskErr)
			return s.store.SetStatus(loadID, StatusFailed, diskErr.Error()), diskErr
		}
		diskPath = path
	}

	spec := VMSpec{
		LoadID:      loadID,
		Hypervisor:  driver.Hypervisor,
		Image:       driver.Image,
		Disk:        diskPath,
		Graphics:    vmGraphics(driver.Graphics),
		Cpus:        driver.Resources.CPUs,
		Memory:      driver.Resources.Memory,
		Environment: cloneStringMap(driver.Environment),
		Directory:   s.root,
		Endpoints:   cloneEndpointSpecs(driver.Endpoints),
	}
	if bootstrapPath, bootstrapErr := s.prepareVirtualMachineGuestEnrollment(load, driver); bootstrapErr != nil {
		s.store.AppendLog(loadID, "prepare guest enrollment bootstrap: %v", bootstrapErr)
	} else {
		spec.GuestEnrollmentPath = bootstrapPath
	}

	machine, err := manager.Start(ctx, spec, stdout, stderr)
	if err != nil {
		s.store.AppendLog(loadID, "start failed: %v", err)
		return s.store.SetStatus(loadID, StatusFailed, err.Error()), err
	}

	s.vmMu.Lock()
	s.virtualMachines[loadID] = machine
	s.vmMu.Unlock()
	command := qemuSystemBinary(runtime.GOARCH)
	commandArgs, argErr := qemuRuntimeArgs(spec, runtime.GOARCH)
	if argErr != nil {
		commandArgs = nil
	}
	argv := append([]string{command}, commandArgs...)
	state := s.store.SetVirtualMachineStarted(
		loadID,
		machine.PID(),
		machine.Identity(),
		argv,
		driver.Hypervisor,
		driver.Image,
		diskPath,
	)
	if hasHealthProbe(load) {
		s.store.RecordHealth(loadID, HealthStarting, "waiting for health probe")
		state = s.store.SetStatus(loadID, StatusStarting, "virtual machine started; waiting for health probe")
	}
	s.store.AppendLog(loadID, "virtual machine started with pid %d", machine.PID())
	s.observeVirtualMachineGuest(load, driver, state.Status)
	go s.monitorVirtualMachine(load, machine, stdout, stderr)
	return state, nil
}

func (s *Supervisor) stopVirtualMachine(ctx context.Context, loadID string, driver *Driver) (State, error) {
	machine := s.lookupVirtualMachine(loadID)
	if machine == nil || !machine.Alive() {
		state := s.store.SetVirtualMachineExited(loadID, StatusStopped, "virtual machine is not running", nil)
		if load, found := s.store.GetRuntimeManifest(loadID); found {
			s.observeVirtualMachineGuest(load, driver, StatusStopped)
		}
		return state, nil
	}

	s.store.SetStatus(loadID, StatusStopping, "stopping virtual machine")
	timeout := 10 * time.Second
	if driver.TimeoutSeconds > 0 {
		timeout = time.Duration(driver.TimeoutSeconds) * time.Second
	}
	if err := machine.Stop(ctx, timeout); err != nil {
		s.store.AppendLog(loadID, "stop failed: %v", err)
		return s.store.SetStatus(loadID, StatusFailed, err.Error()), err
	}
	s.removeVirtualMachine(loadID, machine)
	s.store.AppendLog(loadID, "virtual machine stopped")
	state := s.store.SetVirtualMachineExited(loadID, StatusStopped, "virtual machine stopped", nil)
	if load, found := s.store.GetRuntimeManifest(loadID); found {
		s.observeVirtualMachineGuest(load, driver, StatusStopped)
	}
	return state, nil
}

func (s *Supervisor) lookupVirtualMachine(loadID string) VirtualMachine {
	s.vmMu.Lock()
	machine := s.virtualMachines[loadID]
	s.vmMu.Unlock()
	if machine != nil {
		return machine
	}
	state, ok := s.store.Get(loadID)
	if !ok || state.VirtualMachine == nil || state.VirtualMachine.Process == nil || state.VirtualMachine.Process.PID <= 0 {
		return nil
	}
	process, err := s.processManager.Find(state.VirtualMachine.Process.PID, state.VirtualMachine.Process.Identity)
	if err != nil {
		return nil
	}
	machine = &qemuVirtualMachine{inner: process}
	s.vmMu.Lock()
	s.virtualMachines[loadID] = machine
	s.vmMu.Unlock()
	return machine
}

func (s *Supervisor) removeVirtualMachine(loadID string, machine VirtualMachine) {
	s.vmMu.Lock()
	if current := s.virtualMachines[loadID]; current == machine {
		delete(s.virtualMachines, loadID)
	}
	s.vmMu.Unlock()
}

func (s *Supervisor) monitorVirtualMachine(
	load Manifest,
	machine VirtualMachine,
	stdout, stderr *processLogWriter,
) {
	loadID := load.ID
	err := machine.Wait()
	stdout.Flush()
	stderr.Flush()
	s.removeVirtualMachine(loadID, machine)
	exitCode := managedProcessExitCode(err)
	state, _ := s.store.Get(loadID)
	if state.Status == StatusStopping || state.Status == StatusStopped {
		s.store.SetVirtualMachineExited(loadID, StatusStopped, "virtual machine stopped", exitCode)
		return
	}
	if err != nil {
		s.store.AppendLog(loadID, "virtual machine exited: %v", err)
		s.store.SetVirtualMachineExited(loadID, StatusFailed, "virtual machine exited unexpectedly", exitCode)
		current, _ := s.store.Get(loadID)
		if state.DesiredStatus == StatusRunning && s.restartAllowed(load, current) {
			s.scheduleRestart(load, "virtual machine exited unexpectedly")
		}
		return
	}
	s.store.AppendLog(loadID, "virtual machine exited")
	s.store.SetVirtualMachineExited(loadID, StatusStopped, "virtual machine exited", exitCode)
	policy := effectiveRestartPolicy(load)
	current, _ := s.store.Get(loadID)
	if state.DesiredStatus == StatusRunning && policy.Mode == "always" && s.restartAllowed(load, current) {
		s.scheduleRestart(load, "virtual machine exited")
	} else {
		s.store.SetDesiredStatus(loadID, StatusStopped)
	}
}

func vmGraphics(value string) string {
	if value == "" {
		return "headless"
	}
	return value
}

func (s *Supervisor) observeVMGuestHealth(ctx context.Context, loadID string, driver *Driver) {
	address, ok := guestHealthAddress(driver)
	if !ok {
		s.store.RecordHealth(loadID, HealthNotConfigured, "no guest health probe configured")
		return
	}
	if err := probeVMGuest(ctx, address); err != nil {
		s.store.RecordHealth(loadID, HealthUnhealthy, "guest health probe failed: "+err.Error())
		return
	}
	s.store.RecordHealth(loadID, HealthHealthy, "guest health probe passed")
}

// VMSnapshotList returns the snapshots recorded on the load's disk.
func (s *Supervisor) VMSnapshotList(ctx context.Context, load Manifest) ([]string, error) {
	disk, err := s.vmDiskFor(load)
	if err != nil {
		return nil, err
	}
	return listVMSnapshots(ctx, disk, s.runner)
}

// VMCreateSnapshot snapshots the load's disk and prunes beyond the
// configured retention.
func (s *Supervisor) VMCreateSnapshot(ctx context.Context, load Manifest, name string) error {
	driver, disk, err := s.vmDriverAndDisk(load)
	if err != nil {
		return err
	}
	retention := 0
	if driver.Snapshot != nil {
		retention = driver.Snapshot.Retention
	}
	return createVMSnapshot(ctx, disk, name, retention, s.runner)
}

// VMRestoreSnapshot applies a snapshot to the load's disk. It refuses while
// the virtual machine is running because the backing file is live.
func (s *Supervisor) VMRestoreSnapshot(ctx context.Context, load Manifest, name string) error {
	if machine := s.lookupVirtualMachine(load.ID); machine != nil && machine.Alive() {
		return fmt.Errorf("stop the virtual machine before restoring a snapshot")
	}
	_, disk, err := s.vmDriverAndDisk(load)
	if err != nil {
		return err
	}
	return restoreVMSnapshot(ctx, disk, name, s.runner)
}

func (s *Supervisor) vmDriverAndDisk(load Manifest) (*Driver, string, error) {
	driver, err := s.driverFor(load)
	if err != nil {
		return nil, "", err
	}
	if driver.Kind != DriverVirtualMachine {
		return nil, "", fmt.Errorf("load %s is not a virtual machine", load.ID)
	}
	disk, err := s.vmDiskFor(load)
	if err != nil {
		return nil, "", err
	}
	return driver, disk, nil
}

func (s *Supervisor) vmDiskFor(load Manifest) (string, error) {
	state, ok := s.store.Get(load.ID)
	if ok && state.VirtualMachine != nil && state.VirtualMachine.Disk != "" {
		return state.VirtualMachine.Disk, nil
	}
	driver, err := s.driverFor(load)
	if err != nil {
		return "", err
	}
	if driver.Kind != DriverVirtualMachine {
		return "", fmt.Errorf("load %s is not a virtual machine", load.ID)
	}
	if driver.Disk == "" {
		return "", fmt.Errorf("load %s has no virtual machine disk", load.ID)
	}
	return vmDiskPath(s.root, load.ID), nil
}

func hasHealthProbe(load Manifest) bool {
	return load.Health != nil &&
		(strings.TrimSpace(load.Health.URL) != "" || strings.TrimSpace(load.Health.Command) != "")
}

func effectiveRestartPolicy(load Manifest) RestartPolicy {
	policy := load.Restart
	if policy.Mode == "" {
		policy.Mode = "on-failure"
	}
	if policy.MaxAttempts == 0 {
		policy.MaxAttempts = 10
	}
	if policy.BaseDelaySeconds <= 0 {
		policy.BaseDelaySeconds = 1
	}
	if policy.MaxDelaySeconds <= 0 {
		policy.MaxDelaySeconds = 60
	}
	if policy.UnhealthyThreshold <= 0 {
		policy.UnhealthyThreshold = 3
	}
	return policy
}

func (s *Supervisor) scheduleRestart(load Manifest, message string) State {
	state, _ := s.store.Get(load.ID)
	policy := effectiveRestartPolicy(load)
	attempt := state.Reconcile.RestartAttempts
	delay := time.Duration(policy.BaseDelaySeconds) * time.Second
	maxDelay := time.Duration(policy.MaxDelaySeconds) * time.Second
	for index := 0; index < attempt && delay < maxDelay; index++ {
		if delay > maxDelay/2 {
			delay = maxDelay
			break
		}
		delay *= 2
	}
	if maxDelay > 0 && delay > maxDelay {
		delay = maxDelay
	}
	return s.store.ScheduleRestart(load.ID, message, s.now().Add(delay))
}

func (s *Supervisor) removeManagedProcess(loadID string, process ManagedProcess) {
	s.processMu.Lock()
	if current := s.processes[loadID]; current == process {
		delete(s.processes, loadID)
	}
	s.processMu.Unlock()
}
