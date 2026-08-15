package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const ociLoadServiceID = "main"

func (s *Supervisor) startOCILoad(ctx context.Context, load Manifest, driver *Driver) (State, error) {
	s.store.ResetRestart(load.ID)
	if err := s.runInitializeCommands(ctx, load, driver); err != nil {
		return s.failOCILoad(load.ID, "devcontainer initialize", err)
	}
	spec, err := resolveManagedApplicationSpec(load, driver, s.containerEngines, s.runner)
	if err != nil {
		return s.failOCILoad(load.ID, "resolve managed application spec", err)
	}
	// Inject attached disks: oci disks as bind volumes, and environment hints
	// from every attached disk for the load.
	service := spec.Services[ociLoadServiceID]
	service.Environment = mergedEnvironmentOverrides(service.Environment, s.diskEnvironmentForLoad(load.ID))
	service.Volumes = append(service.Volumes, s.diskVolumesForLoad(load.ID)...)
	spec.Services[ociLoadServiceID] = service
	inventories := s.engines.List()
	if len(inventories) == 0 {
		inventories = s.engines.ProbeAll(ctx)
	}
	plan, err := s.planner.Plan(spec, inventories)
	if err != nil {
		return s.failOCILoad(load.ID, "plan managed application", err)
	}
	if _, err := s.store.SaveApplication(spec, plan); err != nil {
		return s.failOCILoad(load.ID, "save managed application", err)
	}
	if _, err := s.store.SetApplicationDesired(load.ID, ApplicationRunning); err != nil {
		return s.failOCILoad(load.ID, "set managed application desired state", err)
	}

	s.store.SetStatus(load.ID, StatusStarting, "creating managed application")
	record, err := s.applicationController.Up(ctx, load.ID)
	if err != nil {
		return s.failOCILoad(load.ID, "start managed application", err)
	}
	if _, err := s.store.PublishLoadEndpoints(load, driver.Endpoints, s.endpointAdvertiseHost, true); err != nil &&
		!errors.Is(err, ErrControlPlaneNotConfigured) {
		s.store.AppendLog(load.ID, "publish load endpoints: %v", err)
	}
	s.store.AppendLog(load.ID, "managed application %s is running on %s", ociLoadServiceID, applicationEngineSummary(record))
	if hasHealthProbe(load) {
		s.store.RecordHealth(load.ID, HealthStarting, "waiting for health probe")
		return s.store.SetStatus(load.ID, StatusStarting, "managed application started; waiting for health probe"), nil
	}
	return s.store.SetStatus(load.ID, StatusRunning, "managed application running"), nil
}

func (s *Supervisor) stopOCILoad(ctx context.Context, load Manifest) (State, error) {
	return s.stopManagedApplication(ctx, load)
}

func (s *Supervisor) stopManagedApplication(ctx context.Context, load Manifest) (State, error) {
	if _, err := s.store.GetApplication(load.ID); err != nil {
		if errors.Is(err, ErrApplicationNotFound) {
			return s.store.SetStatus(load.ID, StatusStopped, "managed application is not running"), nil
		}
		return s.failOCILoad(load.ID, "load managed application", err)
	}
	s.store.SetStatus(load.ID, StatusStopping, "stopping managed application")
	if _, err := s.store.SetApplicationDesired(load.ID, ApplicationStopped); err != nil {
		return s.failOCILoad(load.ID, "set managed application desired state", err)
	}
	if _, err := s.applicationController.Down(ctx, load.ID); err != nil {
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
	for _, command := range dc.InitializeCommand {
		if err := s.runHostDevContainerCommand(ctx, load, "initialize", command); err != nil {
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
	output, err := s.runner.Run(ctx, s.root, nil, "sh", "-c", command)
	if len(output) > 0 {
		s.store.AppendLog(load.ID, "%s", strings.TrimSpace(string(output)))
	}
	if err != nil {
		return fmt.Errorf("devcontainer %s command %q: %w", stage, command, err)
	}
	return nil
}

func resolveManagedApplicationSpec(load Manifest, driver *Driver, engines *ContainerEngineRegistry, runner Runner) (ApplicationSpec, error) {
	if driver.Kind == DriverDevContainer && driver.DevContainer != nil {
		return ResolveDevContainerApplicationSpecWithRunner(load, driver, engines, runner)
	}
	return ociApplicationSpec(load, driver), nil
}

func (s *Supervisor) ociLogs(ctx context.Context, loadID string, tail int) (string, error) {
	return s.applicationController.Logs(ctx, loadID, ociLoadServiceID, tail)
}

func (s *Supervisor) failOCILoad(loadID, action string, cause error) (State, error) {
	err := fmt.Errorf("%s: %w", action, cause)
	s.store.AppendLog(loadID, "%v", err)
	return s.store.SetStatus(loadID, StatusFailed, err.Error()), err
}

func ociApplicationSpec(load Manifest, driver *Driver) ApplicationSpec {
	service := ApplicationService{
		Image:       driver.Image,
		Build:       cloneImageBuildSpec(driver.Build),
		PullPolicy:  driver.PullPolicy,
		Platform:    driver.Platform,
		Command:     append([]string(nil), driver.Args...),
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
		Replicas:    driver.Replicas,
		Extension: ApplicationServiceExtension{
			Engine:    cloneEnginePlacement(driver.Engine),
			Endpoints: cloneEndpointSpecs(driver.Endpoints),
		},
	}
	networks := make(map[string]NetworkSpec, len(driver.Networks))
	for _, network := range driver.Networks {
		networks[network] = NetworkSpec{}
	}
	return ApplicationSpec{
		Name:     load.ID,
		Networks: networks,
		Services: map[string]ApplicationService{
			ociLoadServiceID: service,
		},
	}
}

func applicationEngineSummary(record ApplicationRecord) string {
	engines := make([]string, 0, len(record.Instances))
	for _, instance := range record.Instances {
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
