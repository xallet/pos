package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var engineNamePattern = regexp.MustCompile(`[^a-zA-Z0-9_.-]+`)

type ApplicationController struct {
	mu      sync.Mutex
	store   *Store
	engines *ContainerEngineRegistry
	gateway *ApplicationGateway
	root    string
}

func NewApplicationController(store *Store, engines *ContainerEngineRegistry) *ApplicationController {
	if engines == nil {
		engines = NewContainerEngineRegistry()
	}
	controller := &ApplicationController{store: store, engines: engines, gateway: NewApplicationGateway(), root: "."}
	controller.configureGatewayAudit()
	return controller
}

func (c *ApplicationController) SetGateway(gateway *ApplicationGateway) {
	if gateway == nil {
		gateway = NewApplicationGateway()
	}
	c.gateway = gateway
	c.configureGatewayAudit()
}

func (c *ApplicationController) configureGatewayAudit() {
	c.gateway.SetAuditSink(func(event ApplicationGatewayAuditEvent) {
		control := c.store.ControlPlane()
		if control == nil {
			return
		}
		entity, err := control.GetEntity()
		if err != nil {
			return
		}
		details := map[string]any{
			"applicationId": event.ApplicationID, "serviceId": event.ServiceID,
			"endpoint": event.Endpoint, "visibility": event.Visibility,
			"remoteAddress": event.RemoteAddress,
		}
		if event.Upstream != "" {
			details["upstream"] = event.Upstream
		}
		control.audit(entity.ID, event.Kind, event.ApplicationID+"/"+event.ServiceID+"/"+event.Endpoint, details)
	})
}

func (c *ApplicationController) SetRoot(root string) {
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	c.root = root
}

func (c *ApplicationController) Up(ctx context.Context, id string) (ApplicationRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, err := c.store.GetApplication(id)
	if err != nil {
		return ApplicationRecord{}, err
	}
	if record.Status == ApplicationRunning {
		observed, observeErr := c.observeLocked(ctx, record)
		if observeErr == nil && observed.Status == ApplicationRunning {
			return observed, nil
		}
		record = observed
	}

	if len(record.Instances) > 0 {
		c.gateway.Stop(id)
		remaining, cleanupErrors := c.cleanupInstances(ctx, record.Instances)
		if len(cleanupErrors) > 0 {
			message := "clean stale application instances: " + strings.Join(cleanupErrors, "; ")
			failed, persistErr := c.store.SetApplicationRuntime(id, ApplicationFailed, remaining, message)
			if persistErr != nil {
				return ApplicationRecord{}, errors.Join(errors.New(message), persistErr)
			}
			return failed, errors.New(message)
		}
	}

	if _, err := c.store.SetApplicationRuntime(id, ApplicationStarting, []ApplicationInstance{}, ""); err != nil {
		return ApplicationRecord{}, err
	}
	preparedPlan, err := c.gateway.Prepare(record.Plan)
	if err != nil {
		return c.failStart(id, nil, err)
	}
	record, err = c.store.SetApplicationPlan(id, preparedPlan)
	if err != nil {
		return c.failStart(id, nil, err)
	}

	order, err := applicationServiceOrder(record.Spec)
	if err != nil {
		return c.failStart(id, nil, err)
	}
	planned := make(map[string]PlannedService, len(record.Plan.Services))
	for _, service := range record.Plan.Services {
		planned[service.ServiceID] = service
	}
	if err := c.ensureVolumes(ctx, record); err != nil {
		return c.failStart(id, nil, err)
	}
	if err := c.ensureNetworks(ctx, record); err != nil {
		return c.failStart(id, nil, err)
	}

	instanceCapacity := 0
	for _, service := range record.Spec.Services {
		instanceCapacity += effectiveReplicas(service)
	}
	instances := make([]ApplicationInstance, 0, instanceCapacity)
	for _, serviceID := range order {
		servicePlan, ok := planned[serviceID]
		if !ok {
			return c.failStart(id, instances, fmt.Errorf("service %s is missing from saved plan", serviceID))
		}
		engine, ok := c.engines.Get(servicePlan.EngineID)
		if !ok {
			return c.failStart(id, instances, fmt.Errorf("engine adapter %s is unavailable", servicePlan.EngineID))
		}
		service := record.Spec.Services[serviceID]
		if err := c.waitForDependencies(ctx, record.Spec, serviceID, instances); err != nil {
			return c.failStart(id, instances, err)
		}
		if service.Build != nil {
			build := c.resolveBuild(*service.Build)
			if err := engine.Build(ctx, service.Image, build, service.Platform); err != nil {
				return c.failStart(id, instances, fmt.Errorf("build service %s: %w", serviceID, err))
			}
		} else if service.PullPolicy != "never" {
			if err := engine.Pull(ctx, service.Image, service.Platform); err != nil {
				return c.failStart(id, instances, fmt.Errorf("pull service %s: %w", serviceID, err))
			}
		}

		sensitiveEnvironment, err := c.resolveSecrets(service)
		if err != nil {
			return c.failStart(id, instances, fmt.Errorf("resolve service %s secrets: %w", serviceID, err))
		}
		for replica := 1; replica <= effectiveReplicas(service); replica++ {
			now := time.Now().UTC()
			instanceSpec := InstanceSpec{
				Name:                 engineInstanceName(record.ID, serviceID, replica),
				ApplicationID:        record.ID,
				ServiceID:            serviceID,
				Image:                service.Image,
				Platform:             service.Platform,
				Command:              append([]string(nil), service.Command...),
				Environment:          applicationRouteEnvironment(record.Plan, serviceID, service.Environment),
				SensitiveEnvironment: sensitiveEnvironment,
				ExtraHosts:           applicationRouteHosts(record.Plan, serviceID),
				Endpoints:            c.gateway.Endpoints(record.ID, serviceID, replica, service.Extension.Endpoints),
				Volumes:              c.resolveVolumes(record.ID, service.Volumes),
				Networks:             c.resolveNetworks(record.ID, service.Networks),
				NetworkAliases:       []string{serviceID},
				Resources:            service.Resources,
				Devices:              append([]DeviceSpec(nil), service.Devices...),
				Health:               cloneContainerHealthSpec(service.Health),
				User:                 service.User,
				WorkingDir:           service.WorkingDir,
				ReadOnly:             service.ReadOnly,
			}
			engineInstance, err := engine.Create(ctx, instanceSpec)
			if err != nil {
				return c.failStart(id, instances, fmt.Errorf("create service %s replica %d: %w", serviceID, replica, err))
			}
			instance := ApplicationInstance{
				ID:             fmt.Sprintf("%s.%s.%d", record.ID, serviceID, replica),
				ServiceID:      serviceID,
				Replica:        replica,
				EngineID:       engine.ID(),
				EngineNativeID: engineInstance.ID,
				Status:         InstanceCreated,
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			instances = append(instances, instance)
			if manager, ok := engine.(ContainerNetworkManager); ok && len(instanceSpec.Networks) > 1 {
				for _, network := range instanceSpec.Networks[1:] {
					if err := manager.ConnectNetwork(ctx, engineInstance, network, instanceSpec.NetworkAliases); err != nil {
						return c.failStart(id, instances, fmt.Errorf("connect service %s replica %d network: %w", serviceID, replica, err))
					}
				}
			}
			if _, err := c.store.SetApplicationRuntime(id, ApplicationStarting, instances, ""); err != nil {
				return c.failStart(id, instances, fmt.Errorf("persist created service %s: %w", serviceID, err))
			}

			if err := engine.Start(ctx, engineInstance); err != nil {
				instances[len(instances)-1].LastError = err.Error()
				instances[len(instances)-1].UpdatedAt = time.Now().UTC()
				return c.failStart(id, instances, fmt.Errorf("start service %s replica %d: %w", serviceID, replica, err))
			}
			instances[len(instances)-1].Status = InstanceRunning
			instances[len(instances)-1].UpdatedAt = time.Now().UTC()
			if _, err := c.store.SetApplicationRuntime(id, ApplicationStarting, instances, ""); err != nil {
				return c.failStart(id, instances, fmt.Errorf("persist running service %s: %w", serviceID, err))
			}
		}
	}

	return c.store.SetApplicationRuntime(id, ApplicationRunning, instances, "")
}

func (c *ApplicationController) Update(
	ctx context.Context,
	spec ApplicationSpec,
	plan ApplicationPlan,
) (ApplicationRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	previous, err := c.store.GetApplication(spec.Name)
	if err != nil {
		return ApplicationRecord{}, err
	}
	if previous.Status != ApplicationRunning {
		return c.store.SaveApplication(spec, plan)
	}
	if len(plan.Routes) > 0 || len(previous.Plan.Routes) > 0 {
		return previous, errors.New("rolling update of Xallet gateway routes is not supported yet; stop the application before updating")
	}
	if hasPublishedEndpoints(previous.Spec) || hasPublishedEndpoints(spec) {
		return previous, errors.New("rolling update with fixed published host ports requires an ingress; stop the application before updating")
	}

	record, err := c.store.SaveApplication(spec, plan)
	if err != nil {
		return previous, err
	}
	if _, err := c.store.SetApplicationDesired(spec.Name, ApplicationRunning); err != nil {
		return previous, err
	}
	if err := c.ensureVolumes(ctx, record); err != nil {
		return c.rollbackUpdate(ctx, previous, nil, err)
	}
	if err := c.ensureNetworks(ctx, record); err != nil {
		return c.rollbackUpdate(ctx, previous, nil, err)
	}

	order, err := applicationServiceOrder(record.Spec)
	if err != nil {
		return c.rollbackUpdate(ctx, previous, nil, err)
	}
	planned := make(map[string]PlannedService, len(record.Plan.Services))
	for _, service := range record.Plan.Services {
		planned[service.ServiceID] = service
	}
	replacements := []ApplicationInstance{}
	for _, serviceID := range order {
		servicePlan, ok := planned[serviceID]
		if !ok {
			return c.rollbackUpdate(ctx, previous, replacements, fmt.Errorf("service %s is missing from update plan", serviceID))
		}
		engine, ok := c.engines.Get(servicePlan.EngineID)
		if !ok {
			return c.rollbackUpdate(ctx, previous, replacements, fmt.Errorf("engine adapter %s is unavailable", servicePlan.EngineID))
		}
		service := record.Spec.Services[serviceID]
		if err := c.waitForDependencies(ctx, record.Spec, serviceID, replacements); err != nil {
			return c.rollbackUpdate(ctx, previous, replacements, err)
		}
		if service.Build != nil {
			if err := engine.Build(ctx, service.Image, c.resolveBuild(*service.Build), service.Platform); err != nil {
				return c.rollbackUpdate(ctx, previous, replacements, fmt.Errorf("build update service %s: %w", serviceID, err))
			}
		} else if service.PullPolicy != "never" {
			if err := engine.Pull(ctx, service.Image, service.Platform); err != nil {
				return c.rollbackUpdate(ctx, previous, replacements, fmt.Errorf("pull update service %s: %w", serviceID, err))
			}
		}
		secrets, err := c.resolveSecrets(service)
		if err != nil {
			return c.rollbackUpdate(ctx, previous, replacements, fmt.Errorf("resolve update service %s secrets: %w", serviceID, err))
		}
		for replica := 1; replica <= effectiveReplicas(service); replica++ {
			now := time.Now().UTC()
			instanceSpec := InstanceSpec{
				Name:                 engineRevisionInstanceName(record.ID, serviceID, record.Revision, replica),
				ApplicationID:        record.ID,
				ServiceID:            serviceID,
				Image:                service.Image,
				Platform:             service.Platform,
				Command:              append([]string(nil), service.Command...),
				Environment:          applicationRouteEnvironment(record.Plan, serviceID, service.Environment),
				SensitiveEnvironment: secrets,
				ExtraHosts:           applicationRouteHosts(record.Plan, serviceID),
				Endpoints:            cloneEndpointSpecs(service.Extension.Endpoints),
				Volumes:              c.resolveVolumes(record.ID, service.Volumes),
				Networks:             c.resolveNetworks(record.ID, service.Networks),
				NetworkAliases:       []string{serviceID},
				Resources:            service.Resources,
				Devices:              append([]DeviceSpec(nil), service.Devices...),
				Health:               cloneContainerHealthSpec(service.Health),
				User:                 service.User,
				WorkingDir:           service.WorkingDir,
				ReadOnly:             service.ReadOnly,
			}
			engineInstance, err := engine.Create(ctx, instanceSpec)
			if err != nil {
				return c.rollbackUpdate(ctx, previous, replacements, fmt.Errorf("create update service %s replica %d: %w", serviceID, replica, err))
			}
			instance := ApplicationInstance{
				ID:             fmt.Sprintf("%s.%s.r%d.%d", record.ID, serviceID, record.Revision, replica),
				ServiceID:      serviceID,
				Replica:        replica,
				EngineID:       engine.ID(),
				EngineNativeID: engineInstance.ID,
				Status:         InstanceCreated,
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			replacements = append(replacements, instance)
			if manager, ok := engine.(ContainerNetworkManager); ok && len(instanceSpec.Networks) > 1 {
				for _, network := range instanceSpec.Networks[1:] {
					if err := manager.ConnectNetwork(ctx, engineInstance, network, instanceSpec.NetworkAliases); err != nil {
						return c.rollbackUpdate(ctx, previous, replacements, err)
					}
				}
			}
			if err := engine.Start(ctx, engineInstance); err != nil {
				return c.rollbackUpdate(ctx, previous, replacements, fmt.Errorf("start update service %s replica %d: %w", serviceID, replica, err))
			}
			replacements[len(replacements)-1].Status = InstanceRunning
			replacements[len(replacements)-1].UpdatedAt = time.Now().UTC()
			combined := append(append([]ApplicationInstance(nil), previous.Instances...), replacements...)
			if _, err := c.store.SetApplicationRuntime(record.ID, ApplicationStarting, combined, "rolling update"); err != nil {
				return c.rollbackUpdate(ctx, previous, replacements, err)
			}
		}
		if err := c.waitForServiceHealth(ctx, record.Spec, serviceID, replacements); err != nil {
			return c.rollbackUpdate(ctx, previous, replacements, err)
		}
	}

	remaining, cleanupErrors := c.cleanupInstances(ctx, previous.Instances)
	if len(cleanupErrors) > 0 {
		combined := append(remaining, replacements...)
		message := "remove previous revision: " + strings.Join(cleanupErrors, "; ")
		failed, persistErr := c.store.SetApplicationRuntime(record.ID, ApplicationFailed, combined, message)
		if persistErr != nil {
			return ApplicationRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}
	return c.store.SetApplicationRuntime(record.ID, ApplicationRunning, replacements, "")
}

func (c *ApplicationController) rollbackUpdate(
	ctx context.Context,
	previous ApplicationRecord,
	replacements []ApplicationInstance,
	cause error,
) (ApplicationRecord, error) {
	_, cleanupErrors := c.cleanupInstances(ctx, replacements)
	if _, err := c.store.SaveApplication(previous.Spec, previous.Plan); err != nil {
		return ApplicationRecord{}, errors.Join(cause, err)
	}
	message := cause.Error()
	if len(cleanupErrors) > 0 {
		message += "; rollback: " + strings.Join(cleanupErrors, "; ")
	}
	record, err := c.store.SetApplicationRuntime(previous.ID, ApplicationRunning, previous.Instances, "")
	if err != nil {
		return ApplicationRecord{}, errors.Join(errors.New(message), err)
	}
	return record, errors.New(message)
}

func hasPublishedEndpoints(spec ApplicationSpec) bool {
	for _, service := range spec.Services {
		for _, endpoint := range service.Extension.Endpoints {
			if endpoint.Published > 0 {
				return true
			}
		}
	}
	return false
}

func (c *ApplicationController) Observe(ctx context.Context, id string) (ApplicationRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	record, err := c.store.GetApplication(id)
	if err != nil {
		return ApplicationRecord{}, err
	}
	return c.observeLocked(ctx, record)
}

func (c *ApplicationController) observeLocked(ctx context.Context, record ApplicationRecord) (ApplicationRecord, error) {
	var err error
	record, err = c.ensureGateway(record)
	if err != nil {
		return record, err
	}
	if len(record.Instances) == 0 {
		return c.store.SetApplicationRuntime(record.ID, ApplicationStopped, []ApplicationInstance{}, "")
	}
	observed := make([]ApplicationInstance, 0, len(record.Instances))
	failures := []string{}
	for _, instance := range record.Instances {
		engine, ok := c.engines.Get(instance.EngineID)
		if !ok {
			instance.Status = InstanceFailed
			instance.LastError = "engine adapter is unavailable"
			observed = append(observed, instance)
			failures = append(failures, instance.ServiceID+": engine adapter is unavailable")
			continue
		}
		state, err := engine.Inspect(ctx, EngineInstance{ID: instance.EngineNativeID, EngineID: instance.EngineID})
		if err != nil {
			instance.Status = InstanceFailed
			instance.LastError = err.Error()
			observed = append(observed, instance)
			failures = append(failures, instance.ServiceID+": "+err.Error())
			continue
		}
		if !state.Exists {
			failures = append(failures, instance.ServiceID+": container is missing")
			continue
		}
		observedAt := time.Now().UTC()
		instance.UpdatedAt = observedAt
		instance.ObservedAt = observedAt
		instance.Health = state.Health
		instance.Healthy = state.Healthy
		instance.LastError = ""
		if state.Running {
			instance.Status = InstanceRunning
			service := record.Spec.Services[instance.ServiceID]
			if service.Health != nil && !state.Healthy {
				reason := "container health is " + state.Health
				if state.Health == "" {
					reason = "container health is unavailable"
				}
				instance.LastError = reason
				failures = append(failures, instance.ServiceID+": "+reason)
			}
		} else {
			instance.Status = InstanceStopped
			failures = append(failures, instance.ServiceID+": container is "+state.Status)
		}
		observed = append(observed, instance)
	}
	if len(failures) == 0 && len(observed) == len(record.Instances) {
		return c.store.SetApplicationRuntime(record.ID, ApplicationRunning, observed, "")
	}
	message := strings.Join(failures, "; ")
	failed, err := c.store.SetApplicationRuntime(record.ID, ApplicationFailed, observed, message)
	if err != nil {
		return ApplicationRecord{}, err
	}
	return failed, errors.New(message)
}

func (c *ApplicationController) ensureGateway(record ApplicationRecord) (ApplicationRecord, error) {
	if len(record.Plan.Routes) == 0 || c.gateway.Has(record.ID) {
		return record, nil
	}
	prepared, err := c.gateway.Prepare(record.Plan)
	if err != nil {
		return record, err
	}
	updated, err := c.store.SetApplicationPlan(record.ID, prepared)
	if err != nil {
		c.gateway.Stop(record.ID)
		return record, err
	}
	return updated, nil
}

func (c *ApplicationController) Down(ctx context.Context, id string) (ApplicationRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, err := c.store.GetApplication(id)
	if err != nil {
		return ApplicationRecord{}, err
	}
	c.gateway.Stop(id)
	if len(record.Instances) == 0 {
		if networkErrors := c.cleanupNetworks(ctx, record); len(networkErrors) > 0 {
			return c.store.SetApplicationRuntime(id, ApplicationFailed, []ApplicationInstance{}, strings.Join(networkErrors, "; "))
		}
		if volumeErrors := c.cleanupVolumes(ctx, record); len(volumeErrors) > 0 {
			return c.store.SetApplicationRuntime(id, ApplicationFailed, []ApplicationInstance{}, strings.Join(volumeErrors, "; "))
		}
		if _, err := c.store.SetApplicationPlan(id, resetApplicationRouteRuntime(record.Plan)); err != nil {
			return ApplicationRecord{}, err
		}
		return c.store.SetApplicationRuntime(id, ApplicationStopped, []ApplicationInstance{}, "")
	}
	if _, err := c.store.SetApplicationRuntime(id, ApplicationStopping, record.Instances, ""); err != nil {
		return ApplicationRecord{}, err
	}
	remaining, cleanupErrors := c.cleanupInstances(ctx, record.Instances)
	if len(cleanupErrors) > 0 {
		message := strings.Join(cleanupErrors, "; ")
		failed, persistErr := c.store.SetApplicationRuntime(id, ApplicationFailed, remaining, message)
		if persistErr != nil {
			return ApplicationRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}
	if networkErrors := c.cleanupNetworks(ctx, record); len(networkErrors) > 0 {
		message := strings.Join(networkErrors, "; ")
		failed, persistErr := c.store.SetApplicationRuntime(id, ApplicationFailed, []ApplicationInstance{}, message)
		if persistErr != nil {
			return ApplicationRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}
	if volumeErrors := c.cleanupVolumes(ctx, record); len(volumeErrors) > 0 {
		message := strings.Join(volumeErrors, "; ")
		failed, persistErr := c.store.SetApplicationRuntime(id, ApplicationFailed, []ApplicationInstance{}, message)
		if persistErr != nil {
			return ApplicationRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}
	if _, err := c.store.SetApplicationPlan(id, resetApplicationRouteRuntime(record.Plan)); err != nil {
		return ApplicationRecord{}, err
	}
	return c.store.SetApplicationRuntime(id, ApplicationStopped, []ApplicationInstance{}, "")
}

func (c *ApplicationController) Logs(ctx context.Context, id, serviceID string, tail int) (string, error) {
	record, err := c.store.GetApplication(id)
	if err != nil {
		return "", err
	}
	for _, instance := range record.Instances {
		if instance.ServiceID != serviceID {
			continue
		}
		engine, ok := c.engines.Get(instance.EngineID)
		if !ok {
			return "", fmt.Errorf("engine adapter %s is unavailable", instance.EngineID)
		}
		return engine.Logs(ctx, EngineInstance{ID: instance.EngineNativeID, EngineID: instance.EngineID}, tail)
	}
	return "", fmt.Errorf("service instance %s not found", serviceID)
}

func (c *ApplicationController) Exec(
	ctx context.Context,
	id string,
	instanceID string,
	command []string,
) (string, error) {
	instance, engine, err := c.applicationInstance(id, instanceID)
	if err != nil {
		return "", err
	}
	operator, ok := engine.(ContainerOperator)
	if !ok {
		return "", fmt.Errorf("engine %s does not support exec", instance.EngineID)
	}
	return operator.Exec(ctx, EngineInstance{ID: instance.EngineNativeID, EngineID: instance.EngineID}, command)
}

func (c *ApplicationController) Stats(
	ctx context.Context,
	id string,
	instanceID string,
) (map[string]string, error) {
	instance, engine, err := c.applicationInstance(id, instanceID)
	if err != nil {
		return nil, err
	}
	operator, ok := engine.(ContainerOperator)
	if !ok {
		return nil, fmt.Errorf("engine %s does not support stats", instance.EngineID)
	}
	return operator.Stats(ctx, EngineInstance{ID: instance.EngineNativeID, EngineID: instance.EngineID})
}

func (c *ApplicationController) GatewayRoutes(id string) ([]ApplicationGatewayRouteView, error) {
	record, err := c.store.GetApplication(id)
	if err != nil {
		return nil, err
	}
	routes := make([]ApplicationGatewayRouteView, 0, len(record.Plan.Routes))
	for _, route := range record.Plan.Routes {
		routes = append(routes, ApplicationGatewayRouteView{
			PlannedRoute: route,
			Stats:        c.gateway.Stats(id, route.ToService, route.Endpoint),
		})
	}
	return routes, nil
}

func (c *ApplicationController) applicationInstance(
	id string,
	instanceID string,
) (ApplicationInstance, ContainerEngine, error) {
	record, err := c.store.GetApplication(id)
	if err != nil {
		return ApplicationInstance{}, nil, err
	}
	for _, instance := range record.Instances {
		if instance.ID != instanceID && instance.EngineNativeID != instanceID {
			continue
		}
		engine, ok := c.engines.Get(instance.EngineID)
		if !ok {
			return ApplicationInstance{}, nil, fmt.Errorf("engine adapter %s is unavailable", instance.EngineID)
		}
		return instance, engine, nil
	}
	return ApplicationInstance{}, nil, fmt.Errorf("application instance %s not found", instanceID)
}

func (c *ApplicationController) failStart(
	id string,
	instances []ApplicationInstance,
	cause error,
) (ApplicationRecord, error) {
	c.gateway.Stop(id)
	if record, err := c.store.GetApplication(id); err == nil {
		_, _ = c.store.SetApplicationPlan(id, resetApplicationRouteRuntime(record.Plan))
	}
	rollbackContext, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	remaining, cleanupErrors := c.cleanupInstances(rollbackContext, instances)
	if record, err := c.store.GetApplication(id); err == nil {
		cleanupErrors = append(cleanupErrors, c.cleanupNetworks(rollbackContext, record)...)
		cleanupErrors = append(cleanupErrors, c.cleanupVolumes(rollbackContext, record)...)
	}
	message := cause.Error()
	if len(cleanupErrors) > 0 {
		message += "; rollback: " + strings.Join(cleanupErrors, "; ")
	}
	record, persistErr := c.store.SetApplicationRuntime(id, ApplicationFailed, remaining, message)
	if persistErr != nil {
		return ApplicationRecord{}, errors.Join(cause, persistErr)
	}
	return record, errors.New(message)
}

func (c *ApplicationController) cleanupInstances(
	ctx context.Context,
	instances []ApplicationInstance,
) ([]ApplicationInstance, []string) {
	remaining := []ApplicationInstance{}
	failures := []string{}
	for index := len(instances) - 1; index >= 0; index-- {
		instance := instances[index]
		engine, ok := c.engines.Get(instance.EngineID)
		if !ok {
			instance.Status = InstanceFailed
			instance.LastError = "engine adapter is unavailable"
			instance.UpdatedAt = time.Now().UTC()
			remaining = append(remaining, instance)
			failures = append(failures, fmt.Sprintf("%s: engine adapter %s is unavailable", instance.ServiceID, instance.EngineID))
			continue
		}
		engineInstance := EngineInstance{ID: instance.EngineNativeID, EngineID: instance.EngineID}
		if instance.Status == InstanceRunning {
			if err := engine.Stop(ctx, engineInstance, 10); err != nil {
				instance.LastError = err.Error()
				instance.UpdatedAt = time.Now().UTC()
				remaining = append(remaining, instance)
				failures = append(failures, fmt.Sprintf("stop %s: %v", instance.ServiceID, err))
				continue
			}
			instance.Status = InstanceStopped
			instance.LastError = ""
			instance.UpdatedAt = time.Now().UTC()
		}
		if err := engine.Remove(ctx, engineInstance); err != nil {
			instance.LastError = err.Error()
			instance.UpdatedAt = time.Now().UTC()
			remaining = append(remaining, instance)
			failures = append(failures, fmt.Sprintf("remove %s: %v", instance.ServiceID, err))
		}
	}
	sort.Slice(remaining, func(i, j int) bool {
		return remaining[i].ServiceID < remaining[j].ServiceID
	})
	return remaining, failures
}

func (c *ApplicationController) waitForDependencies(
	ctx context.Context,
	spec ApplicationSpec,
	serviceID string,
	instances []ApplicationInstance,
) error {
	dependencies := spec.Services[serviceID].DependsOn
	for dependencyID, policy := range dependencies {
		if policy.Condition != "service_healthy" {
			continue
		}
		dependency := spec.Services[dependencyID]
		if dependency.Health == nil {
			// Images may not expose an engine-level health check. Preserve
			// dependency ordering and treat a started dependency as ready.
			continue
		}
		deadline := time.Now().Add(healthWaitLimit(dependency.Health))
		for {
			allHealthy := true
			found := 0
			for _, instance := range instances {
				if instance.ServiceID != dependencyID {
					continue
				}
				found++
				engine, ok := c.engines.Get(instance.EngineID)
				if !ok {
					return fmt.Errorf("wait for dependency %s: engine %s unavailable", dependencyID, instance.EngineID)
				}
				state, err := engine.Inspect(ctx, EngineInstance{ID: instance.EngineNativeID, EngineID: instance.EngineID})
				if err != nil {
					return fmt.Errorf("inspect dependency %s: %w", dependencyID, err)
				}
				if !state.Running || !state.Healthy {
					allHealthy = false
				}
			}
			if found == effectiveReplicas(dependency) && allHealthy {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("dependency %s did not become healthy", dependencyID)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
	}
	return nil
}

func (c *ApplicationController) waitForServiceHealth(
	ctx context.Context,
	spec ApplicationSpec,
	serviceID string,
	instances []ApplicationInstance,
) error {
	service := spec.Services[serviceID]
	if service.Health == nil {
		return nil
	}
	deadline := time.Now().Add(healthWaitLimit(service.Health))
	for {
		found := 0
		allHealthy := true
		for _, instance := range instances {
			if instance.ServiceID != serviceID {
				continue
			}
			found++
			engine, ok := c.engines.Get(instance.EngineID)
			if !ok {
				return fmt.Errorf("wait for service %s: engine %s unavailable", serviceID, instance.EngineID)
			}
			state, err := engine.Inspect(ctx, EngineInstance{ID: instance.EngineNativeID, EngineID: instance.EngineID})
			if err != nil {
				return fmt.Errorf("inspect service %s: %w", serviceID, err)
			}
			if !state.Running || !state.Healthy {
				allHealthy = false
			}
		}
		if found == effectiveReplicas(service) && allHealthy {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("service %s did not become healthy during rolling update", serviceID)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func healthWaitLimit(health *ContainerHealthSpec) time.Duration {
	interval := health.IntervalSeconds
	if interval <= 0 {
		interval = 5
	}
	retries := health.Retries
	if retries <= 0 {
		retries = 10
	}
	start := health.StartPeriodSeconds
	seconds := start + interval*retries
	if seconds < 30 {
		seconds = 30
	}
	return time.Duration(seconds) * time.Second
}

func applicationServiceOrder(spec ApplicationSpec) ([]string, error) {
	ids := sortedServiceIDs(spec.Services)
	state := make(map[string]int, len(ids))
	order := make([]string, 0, len(ids))
	var visit func(string) error
	visit = func(id string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("dependency cycle includes service %s", id)
		case 2:
			return nil
		}
		state[id] = 1
		dependencies := make([]string, 0, len(spec.Services[id].DependsOn))
		for dependency := range spec.Services[id].DependsOn {
			dependencies = append(dependencies, dependency)
		}
		sort.Strings(dependencies)
		for _, dependency := range dependencies {
			if err := visit(dependency); err != nil {
				return err
			}
		}
		state[id] = 2
		order = append(order, id)
		return nil
	}
	for _, id := range ids {
		if err := visit(id); err != nil {
			return nil, err
		}
	}
	return order, nil
}

func engineInstanceName(applicationID, serviceID string, replica int) string {
	name := strings.ToLower(fmt.Sprintf("xallet-%s-%s-%d", applicationID, serviceID, replica))
	name = engineNamePattern.ReplaceAllString(name, "-")
	return strings.Trim(name, "-.")
}

func engineRevisionInstanceName(applicationID, serviceID string, revision, replica int) string {
	name := strings.ToLower(fmt.Sprintf("xallet-%s-%s-r%d-%d", applicationID, serviceID, revision, replica))
	name = engineNamePattern.ReplaceAllString(name, "-")
	return strings.Trim(name, "-.")
}

func (c *ApplicationController) resolveBuild(build ImageBuildSpec) ImageBuildSpec {
	if !filepath.IsAbs(build.Context) {
		build.Context = filepath.Join(c.root, build.Context)
	}
	if build.File == "" {
		build.File = "Containerfile"
	}
	if !filepath.IsAbs(build.File) {
		build.File = filepath.Join(build.Context, build.File)
	}
	return build
}

func (c *ApplicationController) resolveVolumes(applicationID string, volumes []VolumeSpec) []VolumeSpec {
	resolved := append([]VolumeSpec(nil), volumes...)
	for index := range resolved {
		if resolved[index].Type == "xallet" {
			resolved[index].Source = c.xalletVolumePath(applicationID, resolved[index].Source)
			resolved[index].Type = "bind"
		} else if resolved[index].Type == "bind" && !filepath.IsAbs(resolved[index].Source) {
			resolved[index].Source = filepath.Join(c.root, resolved[index].Source)
		}
	}
	return resolved
}

func (c *ApplicationController) xalletVolumePath(applicationID, source string) string {
	return filepath.Join(c.root, ".xallet", "storage", "applications", applicationID, source)
}

func applicationRouteEnvironment(plan ApplicationPlan, serviceID string, environment map[string]string) map[string]string {
	resolved := cloneStringMap(environment)
	for _, route := range plan.Routes {
		if route.FromService == serviceID {
			resolved[route.Environment] = route.URL
		}
	}
	return resolved
}

func applicationRouteHosts(plan ApplicationPlan, serviceID string) map[string]string {
	hosts := map[string]string{}
	for _, route := range plan.Routes {
		if route.FromService == serviceID {
			hosts[route.Hostname] = "host-gateway"
		}
	}
	return hosts
}

func (c *ApplicationController) resolveNetworks(applicationID string, networks []string) []string {
	resolved := make([]string, 0, len(networks))
	for _, network := range networks {
		resolved = append(resolved, managedNetworkName(applicationID, network))
	}
	return resolved
}

func managedNetworkName(applicationID, network string) string {
	return strings.Trim(engineNamePattern.ReplaceAllString(
		strings.ToLower("xallet-"+applicationID+"-"+network),
		"-",
	), "-.")
}

func (c *ApplicationController) ensureNetworks(ctx context.Context, record ApplicationRecord) error {
	if len(record.Spec.Networks) == 0 {
		return nil
	}
	engineIDs := map[EngineID]bool{}
	for _, service := range record.Plan.Services {
		engineIDs[service.EngineID] = true
	}
	for engineID := range engineIDs {
		engine, ok := c.engines.Get(engineID)
		if !ok {
			return fmt.Errorf("engine adapter %s is unavailable", engineID)
		}
		manager, ok := engine.(ContainerNetworkManager)
		if !ok {
			return fmt.Errorf("engine %s does not support application networks", engineID)
		}
		names := make([]string, 0, len(record.Spec.Networks))
		for name := range record.Spec.Networks {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			spec := record.Spec.Networks[name]
			spec.Labels = cloneStringMap(spec.Labels)
			spec.Labels["co.xallet.application"] = record.ID
			if err := manager.EnsureNetwork(ctx, managedNetworkName(record.ID, name), spec); err != nil {
				return fmt.Errorf("ensure network %s on %s: %w", name, engineID, err)
			}
		}
	}
	return nil
}

func (c *ApplicationController) cleanupNetworks(ctx context.Context, record ApplicationRecord) []string {
	failures := []string{}
	engineIDs := map[EngineID]bool{}
	for _, service := range record.Plan.Services {
		engineIDs[service.EngineID] = true
	}
	names := make([]string, 0, len(record.Spec.Networks))
	for name := range record.Spec.Networks {
		names = append(names, name)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for engineID := range engineIDs {
		engine, ok := c.engines.Get(engineID)
		if !ok {
			failures = append(failures, fmt.Sprintf("remove networks: engine %s unavailable", engineID))
			continue
		}
		manager, ok := engine.(ContainerNetworkManager)
		if !ok {
			continue
		}
		for _, name := range names {
			if err := manager.RemoveNetwork(ctx, managedNetworkName(record.ID, name)); err != nil {
				failures = append(failures, fmt.Sprintf("remove network %s on %s: %v", name, engineID, err))
			}
		}
	}
	return failures
}

func (c *ApplicationController) ensureVolumes(ctx context.Context, record ApplicationRecord) error {
	plans := map[string]PlannedService{}
	for _, planned := range record.Plan.Services {
		plans[planned.ServiceID] = planned
	}
	ensured := map[string]bool{}
	for _, serviceID := range sortedServiceIDs(record.Spec.Services) {
		service := record.Spec.Services[serviceID]
		planned, ok := plans[serviceID]
		if !ok {
			continue
		}
		engine, ok := c.engines.Get(planned.EngineID)
		if !ok {
			return fmt.Errorf("engine adapter %s is unavailable", planned.EngineID)
		}
		manager, ok := engine.(ContainerVolumeManager)
		if !ok {
			continue
		}
		for _, volume := range service.Volumes {
			if volume.Type == "xallet" {
				path := c.xalletVolumePath(record.ID, volume.Source)
				if err := os.MkdirAll(path, 0o700); err != nil {
					return fmt.Errorf("prepare Xallet volume %s: %w", volume.Source, err)
				}
				info, err := os.Stat(path)
				if err != nil || !info.IsDir() {
					return fmt.Errorf("Xallet volume %s is not a directory", volume.Source)
				}
				continue
			}
			if volume.Type == "bind" {
				continue
			}
			key := string(planned.EngineID) + "\x00" + volume.Source
			if ensured[key] {
				continue
			}
			labels := map[string]string{
				"co.xallet.application": record.ID,
				"co.xallet.service":     serviceID,
			}
			if err := manager.EnsureVolume(ctx, volume.Source, labels); err != nil {
				return fmt.Errorf("ensure volume %s on %s: %w", volume.Source, planned.EngineID, err)
			}
			ensured[key] = true
		}
	}
	return nil
}

func (c *ApplicationController) cleanupVolumes(ctx context.Context, record ApplicationRecord) []string {
	plans := map[string]PlannedService{}
	for _, planned := range record.Plan.Services {
		plans[planned.ServiceID] = planned
	}
	failures := []string{}
	removed := map[string]bool{}
	for _, serviceID := range sortedServiceIDs(record.Spec.Services) {
		service := record.Spec.Services[serviceID]
		planned, ok := plans[serviceID]
		if !ok {
			continue
		}
		engine, ok := c.engines.Get(planned.EngineID)
		if !ok {
			failures = append(failures, fmt.Sprintf("remove volumes: engine %s unavailable", planned.EngineID))
			continue
		}
		manager, ok := engine.(ContainerVolumeManager)
		if !ok {
			continue
		}
		for _, volume := range service.Volumes {
			if volume.Type == "xallet" && volume.Lifecycle == "application" {
				path := c.xalletVolumePath(record.ID, volume.Source)
				if err := os.RemoveAll(path); err != nil {
					failures = append(failures, fmt.Sprintf("remove Xallet volume %s: %v", volume.Source, err))
				}
				continue
			}
			if volume.Type == "bind" || volume.Lifecycle != "application" {
				continue
			}
			key := string(planned.EngineID) + "\x00" + volume.Source
			if removed[key] {
				continue
			}
			removed[key] = true
			if err := manager.RemoveVolume(ctx, volume.Source); err != nil {
				failures = append(failures, fmt.Sprintf("remove volume %s for %s: %v", volume.Source, serviceID, err))
			}
		}
	}
	return failures
}

func (c *ApplicationController) resolveEnvironment(service ApplicationService) (map[string]string, error) {
	environment := cloneStringMap(service.Environment)
	secrets, err := c.resolveSecrets(service)
	if err != nil {
		return nil, err
	}
	for key, value := range secrets {
		environment[key] = value
	}
	return environment, nil
}

func (c *ApplicationController) resolveSecrets(service ApplicationService) (map[string]string, error) {
	environment := map[string]string{}
	for key, reference := range service.Secrets {
		var value string
		var found bool
		switch {
		case reference.Environment != "":
			value, found = os.LookupEnv(reference.Environment)
		case reference.File != "":
			path := reference.File
			if !filepath.IsAbs(path) {
				path = filepath.Join(c.root, path)
			}
			payload, err := os.ReadFile(path)
			if err == nil {
				value, found = strings.TrimSpace(string(payload)), true
			} else if !os.IsNotExist(err) {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
		}
		if !found {
			if reference.Required {
				return nil, fmt.Errorf("required secret %s is unavailable", key)
			}
			continue
		}
		environment[key] = value
	}
	return environment, nil
}

func cloneEndpointSpecs(values map[string]EndpointSpec) map[string]EndpointSpec {
	cloned := make(map[string]EndpointSpec, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneSecretReferences(values map[string]SecretReference) map[string]SecretReference {
	cloned := make(map[string]SecretReference, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneContainerHealthSpec(value *ContainerHealthSpec) *ContainerHealthSpec {
	if value == nil {
		return nil
	}
	cloned := *value
	cloned.Command = append([]string(nil), value.Command...)
	return &cloned
}

func cloneEnginePlacement(value EnginePlacement) EnginePlacement {
	value.Prefer = append([]EngineID(nil), value.Prefer...)
	value.Avoid = append([]EngineID(nil), value.Avoid...)
	value.Require = append([]string(nil), value.Require...)
	return value
}
