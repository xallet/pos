package runtime

import (
	"context"
	"errors"
	"fmt"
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
}

func NewApplicationController(store *Store, engines *ContainerEngineRegistry) *ApplicationController {
	if engines == nil {
		engines = NewContainerEngineRegistry()
	}
	return &ApplicationController{store: store, engines: engines}
}

func (c *ApplicationController) Up(ctx context.Context, id string) (ApplicationRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, err := c.store.GetApplication(id)
	if err != nil {
		return ApplicationRecord{}, err
	}
	if record.Status == ApplicationRunning {
		return record, nil
	}

	if len(record.Instances) > 0 {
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

	order, err := applicationServiceOrder(record.Spec)
	if err != nil {
		return c.failStart(id, nil, err)
	}
	planned := make(map[string]PlannedService, len(record.Plan.Services))
	for _, service := range record.Plan.Services {
		planned[service.ServiceID] = service
	}

	instances := make([]ApplicationInstance, 0, len(order))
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
		if err := engine.Pull(ctx, service.Image, service.Platform); err != nil {
			return c.failStart(id, instances, fmt.Errorf("pull service %s: %w", serviceID, err))
		}

		now := time.Now().UTC()
		instanceSpec := InstanceSpec{
			Name:          engineInstanceName(record.ID, serviceID),
			ApplicationID: record.ID,
			ServiceID:     serviceID,
			Image:         service.Image,
			Platform:      service.Platform,
			Command:       append([]string(nil), service.Command...),
			Environment:   cloneStringMap(service.Environment),
		}
		engineInstance, err := engine.Create(ctx, instanceSpec)
		if err != nil {
			return c.failStart(id, instances, fmt.Errorf("create service %s: %w", serviceID, err))
		}
		instance := ApplicationInstance{
			ID:             record.ID + "." + serviceID + ".1",
			ServiceID:      serviceID,
			EngineID:       engine.ID(),
			EngineNativeID: engineInstance.ID,
			Status:         InstanceCreated,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		instances = append(instances, instance)
		if _, err := c.store.SetApplicationRuntime(id, ApplicationStarting, instances, ""); err != nil {
			return c.failStart(id, instances, fmt.Errorf("persist created service %s: %w", serviceID, err))
		}

		if err := engine.Start(ctx, engineInstance); err != nil {
			instances[len(instances)-1].LastError = err.Error()
			instances[len(instances)-1].UpdatedAt = time.Now().UTC()
			return c.failStart(id, instances, fmt.Errorf("start service %s: %w", serviceID, err))
		}
		instances[len(instances)-1].Status = InstanceRunning
		instances[len(instances)-1].UpdatedAt = time.Now().UTC()
		if _, err := c.store.SetApplicationRuntime(id, ApplicationStarting, instances, ""); err != nil {
			return c.failStart(id, instances, fmt.Errorf("persist running service %s: %w", serviceID, err))
		}
	}

	return c.store.SetApplicationRuntime(id, ApplicationRunning, instances, "")
}

func (c *ApplicationController) Down(ctx context.Context, id string) (ApplicationRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, err := c.store.GetApplication(id)
	if err != nil {
		return ApplicationRecord{}, err
	}
	if len(record.Instances) == 0 {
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

func (c *ApplicationController) failStart(
	id string,
	instances []ApplicationInstance,
	cause error,
) (ApplicationRecord, error) {
	rollbackContext, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	remaining, cleanupErrors := c.cleanupInstances(rollbackContext, instances)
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

func engineInstanceName(applicationID, serviceID string) string {
	name := strings.ToLower("xallet-" + applicationID + "-" + serviceID + "-1")
	name = engineNamePattern.ReplaceAllString(name, "-")
	return strings.Trim(name, "-.")
}

func cloneStringMap(values map[string]string) map[string]string {
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}
