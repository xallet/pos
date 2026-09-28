package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	packagekernel "github.com/xallet/xallet/kernel"
	"github.com/xallet/xallet/protocol/plugin"
	transportipc "github.com/xallet/xallet/transport/ipc"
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
	root                            string
	ipcRoot                         string
	host                            HostKind
	store                           *Store
	runner                          Runner
	processManager                  ProcessManager
	healthProber                    HealthProber
	engines                         *EngineRegistry
	containerEngines                *ContainerEngineRegistry
	ociManagerPackage               PluginInvoker
	ociManagerPackageID             string
	packageAdapter                  PackageAdapter
	packageAdapterExplicit          bool
	virtualizerPackage              VirtualizerActionAdapter
	virtualizerPackageID            string
	virtualizerDiskPackage          VirtualizerDiskAdapter
	computerPackage                 PluginInvoker
	computerPackageID               string
	interactionEnginePackage        PluginInvoker
	interactionEnginePackageID      string
	displayPackage                  NativeDisplayAdapter
	webviewPackage                  PluginInvoker
	filesystemPackage               PluginInvoker
	filesystemPackageID             string
	filesystemVolumePackage         XSI
	filesystemVolumePackageID       string
	driveMountPackage               *packageDriveMountAdapter
	networkPackage                  NetworkProbeAdapter
	applicationGatewayPackage       PluginInvoker
	applicationGatewayPackageID     string
	peerRouteGatewayPackage         PluginInvoker
	peerRouteGatewayPackageID       string
	secretDelivery                  *runtimeSecretDeliveryBroker
	secretDeliveryMu                sync.Mutex
	secretDeliveryServer            *transportipc.SecretDeliveryServer
	secretDeliveryDone              chan error
	peerRouteFacade                 *runtimePeerRouteFacade
	peerRouteFacadeMu               sync.Mutex
	peerRouteFacadeServer           *transportipc.PeerRouteFacadeServer
	peerRouteFacadeDone             chan error
	deliveryPackageMu               sync.RWMutex
	eventDeliveryPackage            PluginInvoker
	eventDeliveryPackageID          string
	shellPackage                    ShellProbeAdapter
	scriptPackage                   PluginInvoker
	allowScriptFallback             bool
	virtualizers                    *VirtualizerAdapterRegistry
	plugins                         *PluginRegistry
	activePluginManifests           map[string]PluginManifest
	compositionConfigured           bool
	workerHandoffPolicy             packagekernel.WorkerHandoffPolicy
	pocketController                *PocketController
	peerRouteGateway                PeerRouteGateway
	endpointAdvertiseHost           string
	guestEnrollmentNodeControlURL   string
	guestEnrollmentMu               sync.RWMutex
	planner                         PocketPlanner
	processMu                       sync.Mutex
	intentionalStops                map[string]bool
	reconcileMu                     sync.Mutex
	packageSelectionMu              sync.RWMutex
	computerPackageMu               sync.RWMutex
	reconcileWake                   chan struct{}
	vmMu                            sync.Mutex
	driveMountMu                    sync.Mutex
	processes                       map[string]ManagedProcess
	virtualMachines                 map[string]VirtualMachine
	driveMounts                     map[string]ManagedProcess
	vmManagers                      map[VMHypervisor]VirtualMachineManager
	vmPackageManagers               map[VMHypervisor]VirtualMachineManager
	allowVirtualizerFallback        atomic.Bool
	allowProcessFallback            atomic.Bool
	allowWebviewFallback            atomic.Bool
	allowFilesystemFallback         atomic.Bool
	allowFilesystemVolumeFallback   atomic.Bool
	allowDriveMountFallback         atomic.Bool
	allowInstallerFallback          atomic.Bool
	allowOCIFallback                atomic.Bool
	allowApplicationGatewayFallback atomic.Bool
	allowPeerRouteGatewayFallback   atomic.Bool
	allowDisplayFallback            atomic.Bool
	allowComputerFallback           atomic.Bool
	allowInteractionEngineFallback  atomic.Bool
	now                             func() time.Time
	lastOrphanSweep                 time.Time
	lastComputerRefresh             time.Time
}

// SetCompositionConfigured records whether provider selection is controlled by
// an explicit runtime composition. It keeps development-only direct provider
// lookup available for tests and the unconfigured development runtime while
// preventing removed Packages from being rediscovered after composition apply.
func (s *Supervisor) SetCompositionConfigured(configured bool) {
	if s == nil {
		return
	}
	s.reconcileMu.Lock()
	s.packageSelectionMu.Lock()
	s.compositionConfigured = configured
	s.packageSelectionMu.Unlock()
	s.reconcileMu.Unlock()
}

func NewSupervisor(root string, host HostKind, store *Store, runner Runner) *Supervisor {
	return NewSupervisorWithIPCRoot(root, root, host, store, runner)
}

// NewSupervisorWithIPCRoot separates installed artifacts from instance-local
// IPC endpoints. Instances sharing an installation must not share sockets.
func NewSupervisorWithIPCRoot(root, ipcRoot string, host HostKind, store *Store, runner Runner) *Supervisor {
	if runner == nil {
		runner = ExecRunner{}
	}
	supervisor := &Supervisor{
		root:                  root,
		ipcRoot:               ipcRoot,
		host:                  host,
		store:                 store,
		runner:                runner,
		processManager:        ExecProcessManager{},
		healthProber:          NewDefaultHealthProber(runner),
		reconcileWake:         make(chan struct{}, 1),
		processes:             map[string]ManagedProcess{},
		intentionalStops:      map[string]bool{},
		virtualMachines:       map[string]VirtualMachine{},
		activePluginManifests: map[string]PluginManifest{},
		driveMounts:           map[string]ManagedProcess{},
		now:                   func() time.Time { return time.Now().UTC() },
		endpointAdvertiseHost: "127.0.0.1",
	}
	supervisor.engines = NewEngineRegistry()
	supervisor.containerEngines = NewContainerEngineRegistry()
	supervisor.vmManagers = map[VMHypervisor]VirtualMachineManager{
		HypervisorQEMU: NewQEMUManager(nil),
	}
	supervisor.vmPackageManagers = map[VMHypervisor]VirtualMachineManager{}
	supervisor.pocketController = NewPocketController(store, supervisor.containerEngines)
	supervisor.peerRouteGateway = NewPeerRouteGateway()
	supervisor.secretDelivery = newRuntimeSecretDeliveryBroker()
	supervisor.peerRouteFacade = newRuntimePeerRouteFacade(supervisor)
	supervisor.pocketController.SetRoot(root)
	supervisor.packageAdapter = UnavailablePackageAdapter{}
	supervisor.virtualizers = NewVirtualizerAdapterRegistry()
	supervisor.allowDisplayFallback.Store(true)
	supervisor.allowComputerFallback.Store(true)
	supervisor.allowInteractionEngineFallback.Store(true)
	supervisor.plugins = NewPluginRegistry()
	supervisor.workerHandoffPolicy = packagekernel.WorkerHandoffPolicy{AllowRestart: true}
	supervisor.allowScriptFallback = true
	supervisor.allowVirtualizerFallback.Store(true)
	supervisor.allowProcessFallback.Store(true)
	supervisor.allowWebviewFallback.Store(true)
	supervisor.allowFilesystemFallback.Store(true)
	supervisor.allowFilesystemVolumeFallback.Store(true)
	supervisor.allowDriveMountFallback.Store(true)
	supervisor.allowInstallerFallback.Store(true)
	supervisor.allowOCIFallback.Store(true)
	supervisor.allowApplicationGatewayFallback.Store(true)
	supervisor.allowPeerRouteGatewayFallback.Store(true)
	return supervisor
}

func (s *Supervisor) SetEndpointAdvertiseHost(host string) {
	host = strings.TrimSpace(host)
	if host != "" {
		s.endpointAdvertiseHost = host
	}
}

// SetGuestEnrollmentNodeControlURL supplies the parent Node-control endpoint
// used only while launching a virtualized guest. It is not a workload setting
// and is never copied into a registry manifest.
func (s *Supervisor) SetGuestEnrollmentNodeControlURL(value string) {
	s.guestEnrollmentMu.Lock()
	s.guestEnrollmentNodeControlURL = strings.TrimSpace(value)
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

// validatePocketItemServices enforces the Service boundary for an explicit
// composition. Registry Services are the portable implementation selection;
// a missing Service must block the Item instead of being converted into a
// synthetic direct-execution Manifest. The unconfigured development runtime
// intentionally retains its fallback so small local tests and experiments can
// run without a registry bundle.
func (s *Supervisor) validatePocketItemServices(pocket PocketRecord) bool {
	if s == nil || !s.compositionConfigured || s.store == nil {
		return true
	}
	ready := true
	for _, item := range pocket.Items {
		if item.Group == PocketItemGroupCore || isPocketCoreItemKind(item.Kind) {
			continue
		}
		// These are first-class local contracts rather than registry-backed
		// workload Services: reviewed Pocket-owned shell provisioning and a
		// Link capability binding each have their own admission boundary.
		if isPocketCommandOrganizer(item) || isBuilderInstallerOrganizer(item) || item.Uses.Link != nil {
			continue
		}
		serviceID := strings.TrimSpace(item.Source)
		if serviceID == "" {
			s.blockPocketItemService(pocket, item, "Pocket Item requires a registry Service")
			ready = false
			continue
		}
		if _, found := s.store.catalog.GetByServiceID(serviceID); !found {
			s.blockPocketItemService(pocket, item, fmt.Sprintf("registry Service %q is unavailable on this runtime", serviceID))
			ready = false
		}
	}
	return ready
}

func (s *Supervisor) blockPocketItemService(pocket PocketRecord, item PocketItem, message string) {
	for _, loadID := range item.LoadIDs {
		s.store.SetStatus(loadID, StatusBlocked, message)
	}
	if item.Kind == PocketItemOrganizer {
		_, _ = s.store.SetPocketItemState(pocket.PocketID, item.ID, PocketItemState{
			Status: string(StatusBlocked), Message: message, UpdatedAt: s.now(),
		})
	}
}

// publishReconciledLoadState keeps an immediate Pocket action and the periodic
// supervisor loop on one observation path. A successful synchronous start,
// stop, or Link binding transition must be visible to the Computer monitor
// immediately; waiting for the next global pass creates a misleading gap
// between the Pocket response and operator state.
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
		plugin, found = s.resolveExecutionPlugin(item.Plugin.Source, item.Provider, item.Plugin.Version, "")
	} else {
		plugin, found = s.resolveExecutionPlugin("", item.Provider, "", "")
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
				state.Status, state.Message = string(StatusBlocked), "Computer has no observed virtualizer Organizer for the display core"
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
	if defaultProber, ok := prober.(*DefaultHealthProber); ok {
		defaultProber.SetNetworkProbeAdapter(s.networkPackage)
		defaultProber.SetShellProbeAdapter(s.shellPackage)
	}
	s.reconcileMu.Unlock()
}

func (s *Supervisor) SetShellPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if prober, ok := s.healthProber.(*DefaultHealthProber); ok {
		prober.SetShellFallback(enabled)
	}
}

// SetNetworkPackageFallback controls the development-only direct HTTP and TCP
// health probes. Explicit compositions require the Network Observer Organizer
// Package for declared URL checks and virtual-machine guest reachability.
func (s *Supervisor) SetNetworkPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if prober, ok := s.healthProber.(*DefaultHealthProber); ok {
		prober.SetNetworkFallback(enabled)
	}
}

// SetApplicationGatewayPackageFallback controls the development-only direct
// Pocket ingress gateway. An explicit RuntimeComposition must select the
// Application Gateway Organizer Package before a routed Pocket can start.
func (s *Supervisor) SetApplicationGatewayPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowApplicationGatewayFallback.Store(enabled)
	s.reconcileMu.Lock()
	s.applyApplicationGatewayProviderLocked()
	s.reconcileMu.Unlock()
}

// SetPeerRouteGatewayPackageFallback controls the development-only direct
// .xt proxy. Explicit compositions must select the Peer Route Gateway
// Organizer before a distributed route can be realized locally.
func (s *Supervisor) SetPeerRouteGatewayPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowPeerRouteGatewayFallback.Store(enabled)
	s.reconcileMu.Lock()
	s.applyPeerRouteGatewayProviderLocked()
	s.reconcileMu.Unlock()
}

func (s *Supervisor) SetScriptPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.reconcileMu.Lock()
	s.allowScriptFallback = enabled
	s.reconcileMu.Unlock()
}

// SetVirtualizerPackageFallback controls the development-only in-process and
// direct-command virtualizer paths. An explicit composition disables them so
// removing the Virtualizer Organizer Package removes its capability.
func (s *Supervisor) SetVirtualizerPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowVirtualizerFallback.Store(enabled)
}

// SetProcessPackageFallback controls the development-only direct process
// supervisor. Explicit compositions require a Worker Package for long-running
// process Loads.
func (s *Supervisor) SetProcessPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowProcessFallback.Store(enabled)
}

// SetWebviewPackageFallback controls the development-only direct CDP and
// page-scene paths. Explicit compositions require the Webview Organizer
// Package for webview sessions.
func (s *Supervisor) SetWebviewPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowWebviewFallback.Store(enabled)
}

// SetFilesystemPackageFallback controls the development-only direct host
// filesystem usage probe. Explicit compositions require the filesystem
// Observer Organizer Package for host and OCI directory usage.
func (s *Supervisor) SetFilesystemPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowFilesystemFallback.Store(enabled)
}

// SetFilesystemVolumePackageFallback controls the development-only direct
// host-local volume provider. Explicit compositions require the Filesystem
// Organizer Package for volume creation and removal.
func (s *Supervisor) SetFilesystemVolumePackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowFilesystemVolumeFallback.Store(enabled)
	s.reconcileMu.Lock()
	s.applyFilesystemVolumeProviderLocked()
	s.reconcileMu.Unlock()
}

// SetDriveMountPackageFallback controls the development-only direct rclone
// mount path. Explicit compositions should select the Drive Mounter Organizer
// Package instead.
func (s *Supervisor) SetDriveMountPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowDriveMountFallback.Store(enabled)
}

// SetDisplayPackageFallback controls the development-only native permission
// onboarding path. Explicit compositions require the Display Organizer
// Package for permission onboarding.
func (s *Supervisor) SetDisplayPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowDisplayFallback.Store(enabled)
}

// SetComputerPackageFallback controls the development-only direct host
// environment probe. Explicit compositions require the Computer Observer
// Organizer Package for CPU, memory, network, and container facts.
func (s *Supervisor) SetComputerPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowComputerFallback.Store(enabled)
}

// SetInteractionEnginePackageFallback controls the development-only direct
// interaction provider client. Explicit compositions require the selected
// interaction-engine Organizer Package for provider traffic.
func (s *Supervisor) SetInteractionEnginePackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowInteractionEngineFallback.Store(enabled)
}

// SetInstallerPackageFallback controls the development-only direct host
// package-manager path. Explicit compositions require the Installer Manager
// Package for host-load verification and package installation.
func (s *Supervisor) SetInstallerPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowInstallerFallback.Store(enabled)
}

func (s *Supervisor) packageAdapterSnapshot() PackageAdapter {
	if s == nil {
		return UnavailablePackageAdapter{}
	}
	s.reconcileMu.Lock()
	adapter := s.packageAdapterSnapshotLocked()
	s.reconcileMu.Unlock()
	return adapter
}

// packageAdapterSnapshotLocked is used by reconciliation paths that already
// hold Supervisor.reconcileMu.
func (s *Supervisor) packageAdapterSnapshotLocked() PackageAdapter {
	if s == nil {
		return UnavailablePackageAdapter{}
	}
	adapter := s.packageAdapter
	if adapter != nil && !isUnavailablePackageAdapter(adapter) {
		return adapter
	}
	if s.allowInstallerFallback.Load() {
		return HostPackageAdapter{}
	}
	return UnavailablePackageAdapter{}
}

func isUnavailablePackageAdapter(adapter PackageAdapter) bool {
	switch adapter.(type) {
	case nil, UnavailablePackageAdapter, *UnavailablePackageAdapter:
		return true
	default:
		return false
	}
}

// SetPackageAdapter installs the host manager-backed provider used by Pocket
// setup.
// Verification is safe and always allowed; installation is performed only when
// the package setup approval is explicitly approved.
func (s *Supervisor) SetPackageAdapter(adapter PackageAdapter) {
	if adapter == nil {
		adapter = UnavailablePackageAdapter{}
	}
	s.reconcileMu.Lock()
	s.packageAdapter = adapter
	s.packageAdapterExplicit = true
	s.reconcileMu.Unlock()
}

// SetOCIPackageFallback controls the development-only direct engine probe.
// Explicit RuntimeComposition profiles disable it so OCI engine discovery
// comes only from the selected OCI Manager Package.
func (s *Supervisor) SetOCIPackageFallback(enabled bool) {
	if s == nil {
		return
	}
	s.allowOCIFallback.Store(enabled)
	if s.containerEngines != nil {
		s.containerEngines.SetPackageFallback(enabled)
	}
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
	s.containerEngines.SetPackageFallback(s.allowOCIFallback.Load())
	s.pocketController = NewPocketController(s.store, containers)
	s.pocketController.SetRoot(s.root)
	s.applyApplicationGatewayProviderLocked()
	s.applyFilesystemVolumeProviderLocked()
	s.reconcileMu.Unlock()
}

func (s *Supervisor) Start(ctx context.Context, load Manifest) (State, error) {
	s.store.ClearQuarantine(load.ID)
	s.store.ResetRestart(load.ID)

	driver, err := s.driverFor(load)
	if err != nil {
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	if provisioningRunner(driver.Kind) {
		err := errors.New(provisioningRunnerMessage(driver.Kind))
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	if err := s.validateRunnerImplementation(driver); err != nil {
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	if driver.Kind == DriverRemoteControl {
		state, _ := s.store.Get(load.ID)
		return state, fmt.Errorf("load is managed by organizer; update the Pocket Item instead")
	}
	s.store.SetDesiredStatus(load.ID, StatusRunning)
	if !s.reconcileLoadDependencies(load) {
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
	if driver.Kind == DriverProcess && strings.TrimSpace(driver.Package) != "" {
		if s.workerPlacementIsRemote(load) {
			return s.store.SetStatus(load.ID, StatusBlocked, "Worker is placed on another Computer; dispatch the placement explicitly"), errors.New("Worker placement targets another Computer")
		}
		return s.startWorkerPackage(ctx, load, driver)
	}
	if driver.Kind == DriverProcess && managesLongRunningProcess(driver) {
		return s.startManagedProcess(load, driver)
	}
	if driver.Kind == DriverVirtualMachine {
		if isExternalVMHypervisor(driver.Hypervisor) {
			if s.virtualizerPackage != nil {
				result, actionErr := s.virtualizerPackage.Deploy(ctx, load, driver)
				return s.finishVirtualizerPackage(load, result, actionErr, "deploy")
			}
			err := fmt.Errorf("virtualizer Organizer Package is not selected")
			return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
		}
		return s.startVirtualMachine(ctx, load, driver)
	}
	if driver.Kind == DriverDeployCommand {
		return s.startVirtualizerLoad(ctx, load, driver)
	}
	if driver.Kind == DriverLinkContext {
		s.reconcileLinkContextLoad(load)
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
	s.store.ClearQuarantine(load.ID)
	s.store.ResetRestart(load.ID)

	driver, err := s.driverFor(load)
	if err != nil {
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	if provisioningRunner(driver.Kind) {
		s.store.SetDesiredStatus(load.ID, StatusStopped)
		return s.store.SetStatus(load.ID, StatusStopped, "provisioning runner has no standalone lifecycle"), nil
	}
	if err := s.validateRunnerImplementation(driver); err != nil {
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
	if driver.Kind == DriverProcess && strings.TrimSpace(driver.Package) != "" {
		return s.stopWorkerPackage(ctx, load, driver)
	}
	if driver.Kind == DriverProcess && managesLongRunningProcess(driver) {
		return s.stopManagedProcess(ctx, load.ID, driver)
	}
	if driver.Kind == DriverOCI || driver.Kind == DriverDevContainer {
		return s.stopOCILoad(ctx, load)
	}
	if driver.Kind == DriverVirtualMachine {
		if isExternalVMHypervisor(driver.Hypervisor) {
			if s.virtualizerPackage != nil {
				result, actionErr := s.virtualizerPackage.Remove(ctx, load, driver)
				return s.finishVirtualizerPackage(load, result, actionErr, "remove")
			}
			if driver.Hypervisor == HypervisorDeployCommand {
				return s.store.SetStatus(load.ID, StatusStopped, "one-shot virtualizer load is not running"), nil
			}
			err := fmt.Errorf("virtualizer Organizer Package is not selected")
			return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
		}
		return s.stopVirtualMachine(ctx, load.ID, driver)
	}
	if driver.Kind == DriverDeployCommand {
		return s.stopVirtualizerLoad(ctx, load, driver)
	}
	if driver.Kind == DriverLinkContext {
		return s.store.SetStatus(load.ID, StatusStopped, "Link proxy Load stopped"), nil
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
		if state.VirtualMachine == nil {
			continue
		}
		switch state.Status {
		case StatusStarting, StatusRunning, StatusStopping:
		default:
			continue
		}
		if strings.TrimSpace(state.VirtualMachine.PackageID) != "" {
			machine, err := s.recoverPackageVirtualMachine(state.LoadID, *state.VirtualMachine)
			if err != nil || machine == nil || !machine.Alive() {
				message := "virtualizer Organizer Package could not recover the machine"
				if err != nil {
					message += ": " + err.Error()
				}
				s.store.SetVirtualMachineExited(state.LoadID, StatusFailed, message, nil)
				continue
			}
			s.vmMu.Lock()
			s.virtualMachines[state.LoadID] = machine
			s.vmMu.Unlock()
			s.store.SetStatus(state.LoadID, StatusRunning, "virtual machine recovered by Organizer Package after xalletd restart")
			continue
		}
		if state.VirtualMachine.Process == nil {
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
	driver := *target.Driver
	// Process and scripted runners use Package for the execution Worker
	// identity. Keep the declarative implementation field authoritative while
	// preserving direct in-memory Worker manifests that already set Package.
	if strings.TrimSpace(driver.ImplementationPackage) != "" && strings.TrimSpace(driver.Package) == "" &&
		(driver.Kind == DriverProcess || driver.Kind == DriverScriptedLoad) {
		driver.Package = strings.TrimSpace(driver.ImplementationPackage)
	}
	if driver.Kind == DriverKind("package") {
		return nil, fmt.Errorf("%w: package installation belongs to an Organizer Item", ErrUnsupportedDriver)
	}
	return &driver, nil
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
	if !s.allowProcessFallback.Load() {
		err := fmt.Errorf("Worker Package is not selected for long-running process")
		return s.store.SetStatus(loadID, StatusUnsupported, err.Error()), err
	}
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
		if state.DesiredStatus == StatusRunning {
			decision, decisionErr := packagekernel.ReconcileWorker(s.workerExitReconciliationInput(load, current, packagekernel.WorkerTerminationUnexpected))
			if decisionErr != nil || decision.Action == packagekernel.WorkerReconcileFail {
				message := "invalid Worker recovery state"
				if decisionErr == nil {
					message = decision.Message
				}
				s.store.SetStatus(loadID, StatusFailed, message)
			} else if decision.Action == packagekernel.WorkerReconcileRestart || decision.Action == packagekernel.WorkerReconcileStart {
				s.scheduleRestart(load, "managed process exited unexpectedly")
			}
		}
		return
	}
	s.store.AppendLog(loadID, "managed process exited")
	s.store.SetProcessExited(loadID, StatusStopped, "managed process exited", exitCode)
	current, _ := s.store.Get(loadID)
	if state.DesiredStatus != StatusRunning {
		return
	}
	decision, decisionErr := packagekernel.ReconcileWorker(s.workerExitReconciliationInput(load, current, packagekernel.WorkerTerminationNormal))
	if decisionErr != nil || decision.Action == packagekernel.WorkerReconcileFail {
		message := "invalid Worker recovery state"
		if decisionErr == nil {
			message = decision.Message
		}
		s.store.SetStatus(loadID, StatusFailed, message)
	} else if decision.Action == packagekernel.WorkerReconcileRestart || decision.Action == packagekernel.WorkerReconcileStart {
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
	s.vmPackageManagers = make(map[VMHypervisor]VirtualMachineManager)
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
	seen := make(map[VMHypervisor]struct{}, len(s.vmManagers)+len(s.vmPackageManagers))
	adapters := make([]VMHypervisor, 0, len(s.vmManagers)+len(s.vmPackageManagers))
	if s.allowVirtualizerFallback.Load() {
		for hypervisor := range s.vmManagers {
			seen[hypervisor] = struct{}{}
			adapters = append(adapters, hypervisor)
		}
	}
	for hypervisor := range s.vmPackageManagers {
		if _, exists := seen[hypervisor]; !exists {
			adapters = append(adapters, hypervisor)
		}
	}
	sort.Slice(adapters, func(i, j int) bool { return adapters[i] < adapters[j] })
	return adapters
}

func (s *Supervisor) vmManagerFor(hypervisor VMHypervisor) (VirtualMachineManager, bool) {
	s.reconcileMu.Lock()
	if manager, ok := s.vmPackageManagers[hypervisor]; ok {
		s.reconcileMu.Unlock()
		return manager, true
	}
	if !s.allowVirtualizerFallback.Load() {
		s.reconcileMu.Unlock()
		return nil, false
	}
	manager, ok := s.vmManagers[hypervisor]
	s.reconcileMu.Unlock()
	return manager, ok
}

func (s *Supervisor) vmPackageManagerFor(hypervisor VMHypervisor) (VirtualMachineManager, bool) {
	s.reconcileMu.Lock()
	manager, ok := s.vmPackageManagers[hypervisor]
	s.reconcileMu.Unlock()
	return manager, ok
}

func (s *Supervisor) recoverPackageVirtualMachine(loadID string, state VirtualMachineState) (VirtualMachine, error) {
	manager, ok := s.vmPackageManagerFor(state.Hypervisor)
	if !ok {
		return nil, fmt.Errorf("virtualizer Organizer Package %q is not selected", state.PackageID)
	}
	owner, ok := manager.(VirtualMachineManagerPackageMetadata)
	if !ok || !strings.EqualFold(strings.TrimSpace(owner.PackageID()), strings.TrimSpace(state.PackageID)) {
		return nil, fmt.Errorf("virtualizer Organizer Package %q is not the persisted machine owner", state.PackageID)
	}
	recovery, ok := manager.(VirtualMachineRecovery)
	if !ok {
		return nil, fmt.Errorf("virtualizer Organizer Package %q does not support machine recovery", state.PackageID)
	}
	return recovery.Recover(context.Background(), loadID, state.MachineID)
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
		if s.virtualizerDiskPackage == nil {
			err := fmt.Errorf("%w: virtualizer Organizer Package is not selected", ErrUnsupportedDriver)
			s.store.AppendLog(loadID, "provision disk failed: %v", err)
			return s.store.SetStatus(loadID, StatusUnsupported, err.Error()), err
		}
		path := vmDiskPath(s.root, loadID)
		if _, diskErr := s.virtualizerDiskPackage.CreateDisk(ctx, path, driver.Disk, vmDiskFormat(driver.Hypervisor)); diskErr != nil {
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
	var argv []string
	if metadata, ok := machine.(VirtualMachineCommandMetadata); ok {
		argv = metadata.CommandLine()
	}
	var state State
	if metadata, ok := machine.(VirtualMachinePackageMetadata); ok && strings.TrimSpace(metadata.PackageID()) != "" {
		state = s.store.SetVirtualMachineStartedForPackage(
			loadID,
			machine.PID(),
			machine.Identity(),
			argv,
			driver.Hypervisor,
			driver.Image,
			diskPath,
			metadata.PackageID(),
			metadata.MachineID(),
		)
	} else {
		state = s.store.SetVirtualMachineStarted(
			loadID,
			machine.PID(),
			machine.Identity(),
			argv,
			driver.Hypervisor,
			driver.Image,
			diskPath,
		)
	}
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
	if !ok || state.VirtualMachine == nil {
		return nil
	}
	if strings.TrimSpace(state.VirtualMachine.PackageID) != "" {
		machine, err := s.recoverPackageVirtualMachine(loadID, *state.VirtualMachine)
		if err != nil || machine == nil {
			return nil
		}
		s.vmMu.Lock()
		s.virtualMachines[loadID] = machine
		s.vmMu.Unlock()
		return machine
	}
	if state.VirtualMachine.Process == nil || state.VirtualMachine.Process.PID <= 0 {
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
		if state.DesiredStatus == StatusRunning {
			decision, decisionErr := packagekernel.ReconcileWorker(s.workerExitReconciliationInput(load, current, packagekernel.WorkerTerminationUnexpected))
			if decisionErr != nil || decision.Action == packagekernel.WorkerReconcileFail {
				message := "invalid Worker recovery state"
				if decisionErr == nil {
					message = decision.Message
				}
				s.store.SetStatus(loadID, StatusFailed, message)
			} else if decision.Action == packagekernel.WorkerReconcileRestart || decision.Action == packagekernel.WorkerReconcileStart {
				s.scheduleRestart(load, "virtual machine exited unexpectedly")
			}
		}
		return
	}
	s.store.AppendLog(loadID, "virtual machine exited")
	s.store.SetVirtualMachineExited(loadID, StatusStopped, "virtual machine exited", exitCode)
	current, _ := s.store.Get(loadID)
	if state.DesiredStatus != StatusRunning {
		return
	}
	decision, decisionErr := packagekernel.ReconcileWorker(s.workerExitReconciliationInput(load, current, packagekernel.WorkerTerminationNormal))
	if decisionErr != nil || decision.Action == packagekernel.WorkerReconcileFail {
		message := "invalid Worker recovery state"
		if decisionErr == nil {
			message = decision.Message
		}
		s.store.SetStatus(loadID, StatusFailed, message)
	} else if decision.Action == packagekernel.WorkerReconcileRestart || decision.Action == packagekernel.WorkerReconcileStart {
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
	result := s.probeTCPHealth(ctx, address, Manifest{ID: loadID})
	if !result.Configured {
		s.store.RecordHealth(loadID, HealthNotConfigured, firstNonEmpty(result.Message, "no guest health probe configured"))
		return
	}
	if !result.Healthy {
		s.store.RecordHealth(loadID, HealthUnhealthy, "guest health probe failed: "+firstNonEmpty(result.Message, "TCP health probe failed"))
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
	if s.virtualizerDiskPackage == nil {
		return nil, fmt.Errorf("virtualizer Organizer Package is not selected")
	}
	return s.virtualizerDiskPackage.ListSnapshots(ctx, disk)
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
	if s.virtualizerDiskPackage == nil {
		return fmt.Errorf("virtualizer Organizer Package is not selected")
	}
	return s.virtualizerDiskPackage.CreateSnapshot(ctx, disk, name, retention)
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
	if s.virtualizerDiskPackage == nil {
		return fmt.Errorf("virtualizer Organizer Package is not selected")
	}
	return s.virtualizerDiskPackage.RestoreSnapshot(ctx, disk, name)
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
	return packagekernel.NormalizeRestartPolicy(load.Restart)
}

func (s *Supervisor) scheduleRestart(load Manifest, message string) State {
	state, found := s.store.Get(load.ID)
	if !found {
		return State{}
	}
	decision, err := packagekernel.ReconcileWorker(s.workerExitReconciliationInput(load, state, packagekernel.WorkerTerminationUnexpected))
	if err != nil {
		return s.store.SetStatus(load.ID, StatusFailed, "invalid Worker recovery state")
	}
	switch decision.Action {
	case packagekernel.WorkerReconcileFail:
		return s.store.SetStatus(load.ID, StatusFailed, decision.Message)
	case packagekernel.WorkerReconcileWait:
		return state
	case packagekernel.WorkerReconcileStart, packagekernel.WorkerReconcileRestart:
		// Continue below and persist the bounded retry time. The Kernel has
		// already admitted this recovery attempt; this runtime method only
		// records when the next Package invocation may occur.
	default:
		return state
	}
	policy := effectiveRestartPolicy(load)
	attempt := state.Reconcile.RestartAttempts
	delay := packagekernel.RestartDelay(policy, attempt)
	return s.store.ScheduleRestart(load.ID, message, s.now().Add(delay))
}

func (s *Supervisor) removeManagedProcess(loadID string, process ManagedProcess) {
	s.processMu.Lock()
	if current := s.processes[loadID]; current == process {
		delete(s.processes, loadID)
	}
	s.processMu.Unlock()
}
