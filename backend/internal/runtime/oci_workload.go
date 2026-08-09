package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

const ociWorkloadServiceID = "main"

func (s *Supervisor) startOCIWorkload(ctx context.Context, workload Manifest, driver *Driver) (State, error) {
	s.store.ResetRestart(workload.ID)
	if err := s.runInitializeCommands(ctx, workload, driver); err != nil {
		return s.failOCIWorkload(workload.ID, "devcontainer initialize", err)
	}
	spec, err := resolveManagedApplicationSpec(workload, driver, s.containerEngines, s.runner)
	if err != nil {
		return s.failOCIWorkload(workload.ID, "resolve managed application spec", err)
	}
	// Inject attached disks: oci disks as bind volumes, and environment hints
	// from every attached disk for the workload.
	service := spec.Services[ociWorkloadServiceID]
	service.Environment = mergedEnvironmentOverrides(service.Environment, s.diskEnvironmentForWorkload(workload.ID))
	service.Volumes = append(service.Volumes, s.diskVolumesForWorkload(workload.ID)...)
	spec.Services[ociWorkloadServiceID] = service
	inventories := s.engines.List()
	if len(inventories) == 0 {
		inventories = s.engines.ProbeAll(ctx)
	}
	plan, err := s.planner.Plan(spec, inventories)
	if err != nil {
		return s.failOCIWorkload(workload.ID, "plan managed application", err)
	}
	if _, err := s.store.SaveApplication(spec, plan); err != nil {
		return s.failOCIWorkload(workload.ID, "save managed application", err)
	}
	if _, err := s.store.SetApplicationDesired(workload.ID, ApplicationRunning); err != nil {
		return s.failOCIWorkload(workload.ID, "set managed application desired state", err)
	}

	s.store.SetStatus(workload.ID, StatusStarting, "creating managed application")
	record, err := s.applicationController.Up(ctx, workload.ID)
	if err != nil {
		return s.failOCIWorkload(workload.ID, "start managed application", err)
	}
	if _, err := s.store.PublishWorkloadEndpoints(workload, driver.Endpoints, s.endpointAdvertiseHost, true); err != nil &&
		!errors.Is(err, ErrControlPlaneNotConfigured) {
		s.store.AppendLog(workload.ID, "publish workload endpoints: %v", err)
	}
	s.store.AppendLog(workload.ID, "managed application %s is running on %s", ociWorkloadServiceID, applicationEngineSummary(record))
	if hasHealthProbe(workload) {
		s.store.RecordHealth(workload.ID, HealthStarting, "waiting for health probe")
		return s.store.SetStatus(workload.ID, StatusStarting, "managed application started; waiting for health probe"), nil
	}
	return s.store.SetStatus(workload.ID, StatusRunning, "managed application running"), nil
}

func (s *Supervisor) stopOCIWorkload(ctx context.Context, workload Manifest) (State, error) {
	return s.stopManagedApplication(ctx, workload)
}

func (s *Supervisor) stopManagedApplication(ctx context.Context, workload Manifest) (State, error) {
	if _, err := s.store.GetApplication(workload.ID); err != nil {
		if errors.Is(err, ErrApplicationNotFound) {
			return s.store.SetStatus(workload.ID, StatusStopped, "managed application is not running"), nil
		}
		return s.failOCIWorkload(workload.ID, "load managed application", err)
	}
	s.store.SetStatus(workload.ID, StatusStopping, "stopping managed application")
	if _, err := s.store.SetApplicationDesired(workload.ID, ApplicationStopped); err != nil {
		return s.failOCIWorkload(workload.ID, "set managed application desired state", err)
	}
	if _, err := s.applicationController.Down(ctx, workload.ID); err != nil {
		return s.failOCIWorkload(workload.ID, "stop managed application", err)
	}
	if driver, driverErr := s.driverFor(workload); driverErr == nil {
		s.runShutdownCommands(ctx, workload, driver)
		if _, err := s.store.PublishWorkloadEndpoints(workload, driver.Endpoints, s.endpointAdvertiseHost, false); err != nil &&
			!errors.Is(err, ErrControlPlaneNotConfigured) {
			s.store.AppendLog(workload.ID, "disable workload endpoints: %v", err)
		}
	}
	return s.store.SetStatus(workload.ID, StatusStopped, "managed application stopped"), nil
}

// devContainerSpecOf returns the devcontainer definition owned by the driver,
// or nil when the workload is not a devcontainer workload.
func (s *Supervisor) devContainerSpecOf(driver *Driver) *DevContainerSpec {
	if driver == nil || driver.Kind != DriverDevContainer || driver.DevContainer == nil {
		return nil
	}
	return driver.DevContainer
}

// runInitializeCommands runs devcontainer initializeCommand entries on the host
// before the container is built or started. A failing command aborts startup so
// the workload is never launched from a half-initialized host environment.
func (s *Supervisor) runInitializeCommands(ctx context.Context, workload Manifest, driver *Driver) error {
	dc := s.devContainerSpecOf(driver)
	if dc == nil {
		return nil
	}
	for _, command := range dc.InitializeCommand {
		if err := s.runHostDevContainerCommand(ctx, workload, "initialize", command); err != nil {
			return err
		}
	}
	return nil
}

// runShutdownCommands runs devcontainer shutdownCommand entries on the host after
// the container has stopped. Failures are logged but never flip the workload back
// into a failed state; the application is already down.
func (s *Supervisor) runShutdownCommands(ctx context.Context, workload Manifest, driver *Driver) {
	dc := s.devContainerSpecOf(driver)
	if dc == nil {
		return
	}
	for _, command := range dc.ShutdownCommand {
		if err := s.runHostDevContainerCommand(ctx, workload, "shutdown", command); err != nil {
			s.store.AppendLog(workload.ID, "devcontainer shutdown command failed: %v", err)
		}
	}
}

func (s *Supervisor) runHostDevContainerCommand(ctx context.Context, workload Manifest, stage, command string) error {
	s.store.AppendLog(workload.ID, "devcontainer %s command: %s", stage, command)
	output, err := s.runner.Run(ctx, s.root, nil, "sh", "-c", command)
	if len(output) > 0 {
		s.store.AppendLog(workload.ID, "%s", strings.TrimSpace(string(output)))
	}
	if err != nil {
		return fmt.Errorf("devcontainer %s command %q: %w", stage, command, err)
	}
	return nil
}

func resolveManagedApplicationSpec(workload Manifest, driver *Driver, engines *ContainerEngineRegistry, runner Runner) (ApplicationSpec, error) {
	if driver.Kind == DriverDevContainer && driver.DevContainer != nil {
		return ResolveDevContainerApplicationSpecWithRunner(workload, driver, engines, runner)
	}
	return ociApplicationSpec(workload, driver), nil
}

func (s *Supervisor) ociLogs(ctx context.Context, workloadID string, tail int) (string, error) {
	return s.applicationController.Logs(ctx, workloadID, ociWorkloadServiceID, tail)
}

func (s *Supervisor) failOCIWorkload(workloadID, action string, cause error) (State, error) {
	err := fmt.Errorf("%s: %w", action, cause)
	s.store.AppendLog(workloadID, "%v", err)
	return s.store.SetStatus(workloadID, StatusFailed, err.Error()), err
}

func ociApplicationSpec(workload Manifest, driver *Driver) ApplicationSpec {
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
		Name:     workload.ID,
		Networks: networks,
		Services: map[string]ApplicationService{
			ociWorkloadServiceID: service,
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
