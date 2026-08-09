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
	spec, err := resolveManagedApplicationSpec(workload, driver)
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

func (s *Supervisor) startDevContainerWorkload(ctx context.Context, workload Manifest, driver *Driver) (State, error) {
	return s.startOCIWorkload(ctx, workload, driver)
}

func (s *Supervisor) stopDevContainerWorkload(ctx context.Context, workload Manifest) (State, error) {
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
		if _, err := s.store.PublishWorkloadEndpoints(workload, driver.Endpoints, s.endpointAdvertiseHost, false); err != nil &&
			!errors.Is(err, ErrControlPlaneNotConfigured) {
			s.store.AppendLog(workload.ID, "disable workload endpoints: %v", err)
		}
	}
	return s.store.SetStatus(workload.ID, StatusStopped, "managed application stopped"), nil
}

func resolveManagedApplicationSpec(workload Manifest, driver *Driver) (ApplicationSpec, error) {
	if driver.Kind == DriverDevContainer && driver.DevContainer != nil {
		return ResolveDevContainerApplicationSpec(workload, driver)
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
