package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const ociLoadServiceID = "main"

// ErrOCIExecutionBlocked marks an expected, recoverable Computer-runtime
// condition. Reconciliation must leave the Load blocked and wait for the next
// inventory observation instead of treating it as a failing container start.
var ErrOCIExecutionBlocked = errors.New("OCI execution is blocked")

func (s *Supervisor) startOCILoad(ctx context.Context, load Manifest, driver *Driver) (State, error) {
	spec, err := resolveManagedPocketSpec(load, driver, s.containerEngines, s.runner)
	if err != nil {
		return s.failOCILoad(load.ID, "resolve managed application spec", err)
	}
	// Inject attached disks: oci disks as bind volumes, and environment hints
	// from every attached disk for the load.
	service := spec.Items[ociLoadServiceID]
	service.Environment = mergedEnvironmentOverrides(service.Environment, s.diskEnvironmentForLoad(load.ID))
	service.Volumes = append(service.Volumes, s.diskVolumesForLoad(load.ID)...)
	spec.Items[ociLoadServiceID] = service
	if err := s.prepareOCIPeerRoutes(load, spec.Name, ociLoadServiceID); err != nil {
		return s.blockOCILoad(load.ID, "prepare XNI peer routes", err)
	}
	plan, err := s.planPocket(ctx, spec)
	if err != nil {
		if strings.Contains(err.Error(), "no healthy available engine") || strings.Contains(err.Error(), "pinned engine") && strings.Contains(err.Error(), " is ") {
			return s.blockOCILoad(load.ID, "plan managed application", err)
		}
		return s.failOCILoad(load.ID, "plan managed application", err)
	}
	if s.pocketController.hasPeerRouteItemRuntime(load.ID, ociLoadServiceID) {
		for _, item := range plan.Items {
			if item.ItemID == ociLoadServiceID && !supportsXTServiceHosts(item.EngineID) {
				return s.blockOCILoad(load.ID, "prepare XNI peer routes", fmt.Errorf("engine %s does not have verified .xt peer-route host mapping", item.EngineID))
			}
		}
	}
	if err := s.verifyOCIExecutionFoundation(spec, plan); err != nil {
		return s.blockOCILoad(load.ID, "resolve Computer OCI runtime", err)
	}
	s.store.ResetRestart(load.ID)
	if err := s.runInitializeCommands(ctx, load, driver); err != nil {
		return s.failOCILoad(load.ID, "devcontainer initialize", err)
	}
	if _, err := s.store.SavePocket(spec, plan); err != nil {
		return s.failOCILoad(load.ID, "save managed application", err)
	}
	if _, err := s.store.SetPocketDesired(load.ID, PocketRunning); err != nil {
		return s.failOCILoad(load.ID, "set managed application desired state", err)
	}

	s.store.SetStatus(load.ID, StatusStarting, "creating managed application")
	record, err := s.pocketController.Up(ctx, load.ID)
	if err != nil {
		return s.failOCILoad(load.ID, "start managed application", err)
	}
	if _, err := s.store.PublishLoadEndpoints(load, driver.Endpoints, s.endpointAdvertiseHost, true); err != nil &&
		!errors.Is(err, ErrControlPlaneNotConfigured) {
		s.store.AppendLog(load.ID, "publish load endpoints: %v", err)
	}
	s.store.AppendLog(load.ID, "managed application %s is running on %s", ociLoadServiceID, pocketEngineSummary(record))
	if hasHealthProbe(load) {
		s.store.RecordHealth(load.ID, HealthStarting, "waiting for health probe")
		return s.store.SetStatus(load.ID, StatusStarting, "managed application started; waiting for health probe"), nil
	}
	return s.store.SetStatus(load.ID, StatusRunning, "managed application running"), nil
}

func (s *Supervisor) verifyOCIExecutionFoundation(spec PocketSpec, plan PocketPlan) error {
	control := s.store.ControlPlane()
	if control == nil {
		return nil
	}
	for _, item := range plan.Items {
		if _, err := control.ResolveLocalOCIContainerRuntime(item.EngineID); err != nil {
			return err
		}
		if declared, found := spec.Items[item.ItemID]; found {
			if err := control.ValidateLocalOCIResourceCapacity(declared.Resources); err != nil {
				return fmt.Errorf("Container Item %s resource capacity: %w", item.ItemID, err)
			}
		}
	}
	return nil
}

func (s *Supervisor) stopOCILoad(ctx context.Context, load Manifest) (State, error) {
	state, err := s.stopManagedApplication(ctx, load)
	if err == nil {
		s.pocketController.ClearPeerRouteRuntime(load.ID)
	}
	return state, err
}

// prepareOCIPeerRoutes realizes only the active routes consumed by this local
// distributed Item. The Basic credential stays in PocketController memory and
// is injected at instance creation; neither the credential nor local proxy
// port is persisted in the Pocket plan.
func (s *Supervisor) prepareOCIPeerRoutes(load Manifest, applicationID, serviceID string) error {
	control := s.store.ControlPlane()
	if control == nil || s.peerRouteGateway == nil {
		return nil
	}
	pocketID, item, found := s.store.loadPocketContext(load.ID)
	if !found || !pocketCompositionDistributedForLoad(s.store, pocketID, item.ID) {
		return nil
	}
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return err
	}
	leases, err := control.ListRouteLeases(pocketID)
	if err != nil {
		return err
	}
	sensitiveEnvironment := map[string]string{}
	hosts := map[string]string{}
	required := make(map[string]bool, len(item.Connects))
	for _, connection := range item.Connects {
		required[connection.Item+"\x00"+connection.Endpoint] = false
	}
	for _, lease := range leases {
		if lease.SourceNodeID != identity.NodeID || lease.FromService != item.ID || lease.Status != RouteLeaseActive || !lease.ExpiresAt.After(control.now()) {
			continue
		}
		key := lease.ToService + "\x00" + lease.Endpoint
		if _, expected := required[key]; expected {
			required[key] = true
		}
		binding, err := s.peerRouteGateway.Bind(control, lease)
		if err != nil {
			return err
		}
		sensitiveEnvironment[routeEnvironmentName(lease.ToService, lease.Endpoint)] = binding.URL
		hosts[binding.Hostname] = "host-gateway"
	}
	for connection, ready := range required {
		if !ready {
			parts := strings.SplitN(connection, "\x00", 2)
			return fmt.Errorf("distributed peer route to %s.%s is not active", parts[0], parts[1])
		}
	}
	s.pocketController.SetPeerRouteItemRuntime(applicationID, serviceID, sensitiveEnvironment, hosts)
	return nil
}

func pocketCompositionDistributedForLoad(store *Store, pocketID, itemID string) bool {
	pocket, found := store.GetPocketRecord(pocketID)
	if !found || !pocketCompositionDistributed(pocket.Composition) {
		return false
	}
	for _, item := range pocket.Items {
		if item.ID == itemID {
			return item.Kind == PocketItemContainer
		}
	}
	return false
}

func (s *Supervisor) stopManagedApplication(ctx context.Context, load Manifest) (State, error) {
	if _, err := s.store.GetPocketRuntime(load.ID); err != nil {
		if errors.Is(err, ErrPocketNotFound) {
			return s.store.SetStatus(load.ID, StatusStopped, "managed application is not running"), nil
		}
		return s.failOCILoad(load.ID, "load managed application", err)
	}
	s.store.SetStatus(load.ID, StatusStopping, "stopping managed application")
	if _, err := s.store.SetPocketDesired(load.ID, PocketStopped); err != nil {
		return s.failOCILoad(load.ID, "set managed application desired state", err)
	}
	if _, err := s.pocketController.Down(ctx, load.ID); err != nil {
		return s.failOCILoad(load.ID, "stop managed application", err)
	}
	if driver, driverErr := s.driverFor(load); driverErr == nil {
		s.runShutdownCommands(ctx, load, driver)
		if _, err := s.store.PublishLoadEndpoints(load, driver.Endpoints, s.endpointAdvertiseHost, false); err != nil &&
			!errors.Is(err, ErrControlPlaneNotConfigured) {
			s.store.AppendLog(load.ID, "disable load endpoints: %v", err)
		}
	}
	return s.store.SetStatus(load.ID, StatusStopped, "managed application stopped"), nil
}

// devContainerSpecOf returns the devcontainer definition owned by the driver,
// or nil when the load is not a devcontainer load.
func (s *Supervisor) devContainerSpecOf(driver *Driver) *DevContainerSpec {
	if driver == nil || driver.Kind != DriverDevContainer || driver.DevContainer == nil {
		return nil
	}
	return driver.DevContainer
}

// runInitializeCommands runs devcontainer initializeCommand entries on the host
// before the container is built or started. A failing command aborts startup so
// the load is never launched from a half-initialized host environment.
func (s *Supervisor) runInitializeCommands(ctx context.Context, load Manifest, driver *Driver) error {
	dc := s.devContainerSpecOf(driver)
	if dc == nil {
		return nil
	}
	for index, command := range dc.InitializeCommand {
		if err := s.runHostDevContainerCommand(ctx, load, fmt.Sprintf("initialize-%d", index), command); err != nil {
			return err
		}
	}
	return nil
}

// runShutdownCommands runs devcontainer shutdownCommand entries on the host after
// the container has stopped. Failures are logged but never flip the load back
// into a failed state; the application is already down.
func (s *Supervisor) runShutdownCommands(ctx context.Context, load Manifest, driver *Driver) {
	dc := s.devContainerSpecOf(driver)
	if dc == nil {
		return
	}
	for _, command := range dc.ShutdownCommand {
		if err := s.runHostDevContainerCommand(ctx, load, "shutdown", command); err != nil {
			s.store.AppendLog(load.ID, "devcontainer shutdown command failed: %v", err)
		}
	}
}

func (s *Supervisor) runHostDevContainerCommand(ctx context.Context, load Manifest, stage, command string) error {
	s.store.AppendLog(load.ID, "devcontainer %s command: %s", stage, command)
	s.reconcileMu.Lock()
	scriptPackage := s.scriptPackage
	allowScriptFallback := s.allowScriptFallback
	s.reconcileMu.Unlock()
	if scriptPackage != nil {
		adapter, ok := newScriptTaskPackageAdapter(scriptPackage, scriptPackage.ID(), s.publishWorkerEvents).(scriptCommandPackageAdapter)
		if !ok {
			return fmt.Errorf("script Worker Package does not provide command execution")
		}
		output, err := adapter.ExecuteCommand(ctx, load, stage, command)
		if len(output) > 0 {
			s.store.AppendLog(load.ID, "%s", strings.TrimSpace(output))
		}
		return err
	}
	if !allowScriptFallback {
		return errors.New("script Worker Package is not provided by the active composition")
	}
	output, err := s.runner.Run(ctx, s.root, nil, "sh", "-c", command)
	if len(output) > 0 {
		s.store.AppendLog(load.ID, "%s", strings.TrimSpace(string(output)))
	}
	if err != nil {
		return fmt.Errorf("devcontainer %s command %q: %w", stage, command, err)
	}
	return nil
}

func resolveManagedPocketSpec(load Manifest, driver *Driver, engines *ContainerEngineRegistry, runner Runner) (PocketSpec, error) {
	if driver.Kind == DriverDevContainer && driver.DevContainer != nil {
		return ResolveDevContainerPocketSpecWithRunner(load, driver, engines, runner)
	}
	return ociPocketSpec(load, driver), nil
}

func (s *Supervisor) ociLogs(ctx context.Context, loadID string, tail int) (string, error) {
	return s.pocketController.Logs(ctx, loadID, ociLoadServiceID, tail)
}

func (s *Supervisor) failOCILoad(loadID, action string, cause error) (State, error) {
	err := fmt.Errorf("%s: %w", action, cause)
	s.store.AppendLog(loadID, "%v", err)
	return s.store.SetStatus(loadID, StatusFailed, err.Error()), err
}

func (s *Supervisor) blockOCILoad(loadID, action string, cause error) (State, error) {
	err := fmt.Errorf("%w: %s: %v", ErrOCIExecutionBlocked, action, cause)
	s.store.AppendLog(loadID, "%v", err)
	return s.store.SetStatus(loadID, StatusBlocked, err.Error()), err
}

func ociPocketSpec(load Manifest, driver *Driver) PocketSpec {
	service := PocketItem{
		Image:       driver.Image,
		Build:       cloneImageBuildSpec(driver.Build),
		PullPolicy:  driver.PullPolicy,
		Platform:    driver.Platform,
		Command:     ociContainerCommand(driver.Command, driver.Args),
		Environment: cloneStringMap(driver.Environment),
		Secrets:     cloneSecretReferences(driver.Secrets),
		Volumes:     append([]VolumeSpec(nil), driver.Volumes...),
		Networks:    append([]string(nil), driver.Networks...),
		Resources:   driver.Resources,
		Devices:     append([]DeviceSpec(nil), driver.Devices...),
		Health:      cloneContainerHealthSpec(driver.ContainerHealth),
		User:        driver.User,
		WorkingDir:  driver.WorkingDir,
		ReadOnly:    driver.ReadOnly,
		RunArgs:     append([]string(nil), driver.RunArgs...),
		Replicas:    driver.Replicas,
		Extension: PocketItemExtension{
			Engine:    cloneEnginePlacement(driver.Engine),
			Endpoints: cloneEndpointSpecs(driver.Endpoints),
		},
	}
	networks := make(map[string]NetworkSpec, len(driver.Networks))
	for _, network := range driver.Networks {
		networks[network] = NetworkSpec{}
	}
	return PocketSpec{
		Name:     load.ID,
		Networks: networks,
		Items: map[string]PocketItem{
			ociLoadServiceID: service,
		},
	}
}

// ociContainerCommand preserves the two declarative command forms accepted by
// registry manifests. A driver may provide a conventional executable plus
// arguments, or an argument-only command when its reusable driver already
// assembled the complete container command.
func ociContainerCommand(command string, args []string) []string {
	command = strings.TrimSpace(command)
	if command == "" {
		return append([]string(nil), args...)
	}
	result := make([]string, 0, len(args)+1)
	result = append(result, command)
	return append(result, args...)
}

func pocketEngineSummary(record PocketRuntimeRecord) string {
	engines := make([]string, 0, len(record.Loads))
	for _, instance := range record.Loads {
		engines = append(engines, string(instance.EngineID))
	}
	if len(engines) == 0 {
		return "unknown engine"
	}
	return strings.Join(engines, ", ")
}

func cloneImageBuildSpec(build *ImageBuildSpec) *ImageBuildSpec {
	if build == nil {
		return nil
	}
	cloned := *build
	return &cloned
}
