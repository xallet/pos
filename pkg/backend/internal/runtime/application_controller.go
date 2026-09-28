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

const defaultStartupDeadline = 30 * time.Second
const rolloutRollbackDeadline = 30 * time.Second

var errPocketReadinessDeadline = errors.New("pocket readiness deadline exceeded")

const probeConcurrency = 4

type dependencyConditionKind int

const (
	dependencyConditionNone dependencyConditionKind = iota
	dependencyConditionStarted
	dependencyConditionHealthy
)

type PocketController struct {
	mu             sync.Mutex
	store          *Store
	engines        *ContainerEngineRegistry
	gateway        ApplicationGateway
	localXSI       XSI
	root           string
	peerRouteMu    sync.RWMutex
	peerRouteItems map[string]map[string]peerRouteItemRuntime
}

type peerRouteItemRuntime struct {
	SensitiveEnvironment map[string]string
	Hosts                map[string]string
}

func NewPocketController(store *Store, engines *ContainerEngineRegistry) *PocketController {
	if engines == nil {
		engines = NewContainerEngineRegistry()
	}
	controller := &PocketController{store: store, engines: engines, gateway: newDirectApplicationGateway(NewPocketGateway()), localXSI: LocalXSI{}, root: ".", peerRouteItems: map[string]map[string]peerRouteItemRuntime{}}
	controller.configureGatewayAudit()
	return controller
}

// SetPeerRouteItemRuntime installs ephemeral peer-route credentials for one
// local OCI application Item. These values are intentionally not placed in a
// PocketSpec: the signed lease and its bearer credential are live Computer
// state, never portable Pocket intent or durable configuration.
func (c *PocketController) SetPeerRouteItemRuntime(applicationID, serviceID string, sensitiveEnvironment, hosts map[string]string) {
	c.peerRouteMu.Lock()
	defer c.peerRouteMu.Unlock()
	if len(sensitiveEnvironment) == 0 && len(hosts) == 0 {
		if services := c.peerRouteItems[applicationID]; services != nil {
			delete(services, serviceID)
			if len(services) == 0 {
				delete(c.peerRouteItems, applicationID)
			}
		}
		return
	}
	if c.peerRouteItems[applicationID] == nil {
		c.peerRouteItems[applicationID] = map[string]peerRouteItemRuntime{}
	}
	c.peerRouteItems[applicationID][serviceID] = peerRouteItemRuntime{SensitiveEnvironment: cloneStringMap(sensitiveEnvironment), Hosts: cloneStringMap(hosts)}
}

func (c *PocketController) ClearPeerRouteRuntime(applicationID string) {
	c.peerRouteMu.Lock()
	delete(c.peerRouteItems, applicationID)
	c.peerRouteMu.Unlock()
}

func (c *PocketController) peerRouteItemRuntime(applicationID, serviceID string) peerRouteItemRuntime {
	c.peerRouteMu.RLock()
	value := c.peerRouteItems[applicationID][serviceID]
	c.peerRouteMu.RUnlock()
	return peerRouteItemRuntime{SensitiveEnvironment: cloneStringMap(value.SensitiveEnvironment), Hosts: cloneStringMap(value.Hosts)}
}

func (c *PocketController) hasPeerRouteItemRuntime(applicationID, serviceID string) bool {
	runtime := c.peerRouteItemRuntime(applicationID, serviceID)
	return len(runtime.SensitiveEnvironment) > 0 || len(runtime.Hosts) > 0
}

func (c *PocketController) SetGateway(gateway *PocketGateway) {
	c.SetApplicationGateway(newDirectApplicationGateway(gateway))
}

// SetApplicationGateway installs the selected application ingress boundary.
// Explicit compositions supply the Organizer Package; the direct gateway is
// retained only for unconfigured development and isolated tests.
func (c *PocketController) SetApplicationGateway(gateway ApplicationGateway) {
	if gateway == nil {
		gateway = newDirectApplicationGateway(NewPocketGateway())
	}
	c.mu.Lock()
	previous := c.gateway
	c.gateway = gateway
	c.mu.Unlock()
	c.configureGatewayAudit()
	if previous != nil {
		_ = previous.Close(context.Background())
	}
}

func (c *PocketController) configureGatewayAudit() {
	c.mu.Lock()
	gateway := c.gateway
	c.mu.Unlock()
	if gateway == nil {
		return
	}
	gateway.SetAuditSink(func(event PocketGatewayAuditEvent) {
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
		}
		control.audit(entity.ID, event.Kind, event.ApplicationID+"/"+event.ServiceID+"/"+event.Endpoint, details)
	})
}

func (c *PocketController) SetRoot(root string) {
	if strings.TrimSpace(root) == "" {
		root = "."
	}
	c.root = root
}

// SetLocalXSI binds the selected host-local volume boundary. The default is
// the direct development provider; explicit compositions replace it with the
// filesystem Organizer Package or an unavailable boundary.
func (c *PocketController) SetLocalXSI(provider XSI) {
	if c == nil {
		return
	}
	if provider == nil {
		provider = unavailableLocalXSI{}
	}
	c.mu.Lock()
	c.localXSI = provider
	c.mu.Unlock()
}

func (c *PocketController) Up(ctx context.Context, id string) (PocketRuntimeRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, err := c.store.GetPocketRuntime(id)
	if err != nil {
		return PocketRuntimeRecord{}, err
	}
	if record.Status == PocketRunning {
		observed, observeErr := c.observeLocked(ctx, record)
		if observeErr == nil && observed.Status == PocketRunning {
			return observed, nil
		}
		record = observed
	}

	if len(record.Loads) > 0 {
		if len(record.Plan.Routes) > 0 {
			_ = c.gateway.Stop(ctx, id)
		}
		remaining, cleanupErrors := c.cleanupLoads(ctx, record.Loads)
		if len(cleanupErrors) > 0 {
			message := "clean stale application loads: " + strings.Join(cleanupErrors, "; ")
			failed, persistErr := c.store.SetPocketRuntime(id, PocketFailed, remaining, message)
			if persistErr != nil {
				return PocketRuntimeRecord{}, errors.Join(errors.New(message), persistErr)
			}
			return failed, errors.New(message)
		}
		if err := c.detachApplicationNetworks(id, record.Loads); err != nil {
			return c.failStart(id, nil, fmt.Errorf("clear stale network attachments: %w", err))
		}
	}

	// Sweep any residual containers left by a crash or interrupted previous
	// run that are not in the persisted record. These can hold published ports
	// (e.g. 3000/9222) and prevent this start from programming networking.
	if residualErrors := c.cleanupResidualContainers(ctx, record); len(residualErrors) > 0 {
		message := "clean residual application containers: " + strings.Join(residualErrors, "; ")
		failed, persistErr := c.store.SetPocketRuntime(id, PocketFailed, []Load{}, message)
		if persistErr != nil {
			return PocketRuntimeRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}

	if _, err := c.store.SetPocketRuntime(id, PocketStarting, []Load{}, ""); err != nil {
		return PocketRuntimeRecord{}, err
	}
	preparedPlan, err := c.gateway.Prepare(ctx, record.Plan)
	if err != nil {
		return c.failStart(id, nil, err)
	}
	record, err = c.store.SetPocketPlan(id, preparedPlan)
	if err != nil {
		return c.failStart(id, nil, err)
	}
	if err := c.refreshRouteLeases(record); err != nil {
		return c.failStart(id, nil, fmt.Errorf("publish route leases: %w", err))
	}

	order, err := pocketItemOrder(record.Spec)
	if err != nil {
		return c.failStart(id, nil, err)
	}
	planned := make(map[string]PlannedItem, len(record.Plan.Items))
	for _, service := range record.Plan.Items {
		planned[service.ItemID] = service
	}
	if err := c.ensureVolumes(ctx, record); err != nil {
		return c.failStart(id, nil, err)
	}
	if err := c.ensureNetworks(ctx, record); err != nil {
		return c.failStart(id, nil, err)
	}

	instanceCapacity := 0
	for _, service := range record.Spec.Items {
		instanceCapacity += effectiveReplicas(service)
	}
	loads := make([]Load, 0, instanceCapacity)
	for _, serviceID := range order {
		servicePlan, ok := planned[serviceID]
		if !ok {
			return c.failStart(id, loads, fmt.Errorf("service %s is missing from saved plan", serviceID))
		}
		engine, ok := c.engines.Get(servicePlan.EngineID)
		if !ok {
			return c.failStart(id, loads, fmt.Errorf("engine adapter %s is unavailable", servicePlan.EngineID))
		}
		service := record.Spec.Items[serviceID]
		if err := c.waitForDependencies(ctx, record.Spec, serviceID, loads); err != nil {
			return c.failStart(id, loads, err)
		}
		if service.Build != nil {
			if err := requireXRIOperation(engine, XRIOperationBuild); err != nil {
				return c.failStart(id, loads, fmt.Errorf("prepare service %s: %w", serviceID, err))
			}
			build := c.resolveBuild(*service.Build)
			if err := engine.Build(ctx, service.Image, build, service.Platform); err != nil {
				return c.failStart(id, loads, fmt.Errorf("build service %s: %w", serviceID, err))
			}
		} else if service.PullPolicy != "never" {
			if err := requireXRIOperation(engine, XRIOperationPull); err != nil {
				return c.failStart(id, loads, fmt.Errorf("prepare service %s: %w", serviceID, err))
			}
			if err := engine.Pull(ctx, service.Image, service.Platform); err != nil {
				return c.failStart(id, loads, fmt.Errorf("pull service %s: %w", serviceID, err))
			}
		}

		sensitiveEnvironment, err := c.resolveSecrets(service)
		if err != nil {
			return c.failStart(id, loads, fmt.Errorf("resolve service %s secrets: %w", serviceID, err))
		}
		sensitiveEnvironment = c.pocketRuntimeSensitiveEnvironment(record.Plan, serviceID, sensitiveEnvironment)
		for replica := 1; replica <= effectiveReplicas(service); replica++ {
			now := time.Now().UTC()
			loadID := pocketLoadID(record.ID, serviceID, replica)
			containerID := containerIDForLoad(loadID)
			instanceSpec := InstanceSpec{
				Name:                 engineInstanceName(record.ID, serviceID, replica),
				ContainerID:          containerID,
				ApplicationID:        record.ID,
				ServiceID:            serviceID,
				Image:                service.Image,
				Platform:             service.Platform,
				Command:              append([]string(nil), service.Command...),
				Environment:          c.pocketRuntimeRouteEnvironment(record.Plan, serviceID, service.Environment),
				SensitiveEnvironment: sensitiveEnvironment,
				ExtraHosts:           c.pocketRouteHosts(record.Plan, serviceID),
				Endpoints:            applicationGatewayEndpoints(record.Plan, serviceID, replica, service.Extension.Endpoints),
				Volumes:              c.resolveServiceVolumes(record, service.Volumes, service.Mounts),
				Networks:             c.resolveNetworks(record.ID, service.Networks),
				NetworkAliases:       []string{serviceID},
				Resources:            service.Resources,
				Devices:              append([]DeviceSpec(nil), service.Devices...),
				Health:               cloneContainerHealthSpec(service.Health),
				User:                 service.User,
				WorkingDir:           service.WorkingDir,
				ReadOnly:             service.ReadOnly,
				Init:                 service.Init,
				Privileged:           service.Privileged,
				CapAdd:               append([]string(nil), service.CapAdd...),
				SecurityOpt:          append([]string(nil), service.SecurityOpt...),
				RunArgs:              append([]string(nil), service.RunArgs...),
				PreStartCommands:     append([]string(nil), service.PreStartCommands...),
				PostStartCommands:    append([]string(nil), service.PostStartCommands...),
			}
			if err := requireXRIOperation(engine, XRIOperationCreate); err != nil {
				return c.failStart(id, loads, fmt.Errorf("create service %s: %w", serviceID, err))
			}
			engineInstance, err := engine.Create(ctx, instanceSpec)
			if err != nil {
				return c.failStart(id, loads, fmt.Errorf("create service %s replica %d: %w", serviceID, replica, err))
			}
			// Container identity is kernel-owned; provider adapters must not
			// replace it with a native engine identity.
			engineInstance.ContainerID = containerID
			if len(instanceSpec.PreStartCommands) > 0 {
				if operator, ok := engine.(ContainerOperator); ok {
					for _, command := range instanceSpec.PreStartCommands {
						fields := strings.Fields(command)
						if len(fields) == 0 {
							continue
						}
						if _, execErr := operator.Exec(ctx, engineInstance, fields); execErr != nil {
							c.store.AppendLog(record.ID, "pre-start command failed for %s: %v", serviceID, execErr)
						}
					}
				}
			}
			instance := Load{
				ID:             fmt.Sprintf("%s.%s.%d", record.ID, serviceID, replica),
				LoadID:         loadID,
				ContainerID:    containerID,
				ServiceID:      serviceID,
				PocketID:       servicePlan.PocketID,
				Replica:        replica,
				EngineID:       engine.ID(),
				EngineNativeID: engineInstance.ID,
				Status:         LoadCreated,
				CreatedAt:      now,
				UpdatedAt:      now,
			}
			loads = append(loads, instance)
			if manager, ok := engine.(XNI); ok && len(instanceSpec.Networks) > 1 {
				for _, network := range instanceSpec.Networks[1:] {
					if err := manager.ConnectNetwork(ctx, engineInstance, network, instanceSpec.NetworkAliases); err != nil {
						return c.failStart(id, loads, fmt.Errorf("connect service %s replica %d network: %w", serviceID, replica, err))
					}
				}
			}
			if err := c.attachApplicationNetworks(id, serviceID, instance, service.Networks, instanceSpec.NetworkAliases); err != nil {
				return c.failStart(id, loads, fmt.Errorf("persist network attachments for service %s: %w", serviceID, err))
			}
			if _, err := c.store.SetPocketRuntime(id, PocketStarting, loads, ""); err != nil {
				return c.failStart(id, loads, fmt.Errorf("persist created service %s: %w", serviceID, err))
			}

			if err := requireXRIOperation(engine, XRIOperationStart); err != nil {
				return c.failStart(id, loads, fmt.Errorf("start service %s: %w", serviceID, err))
			}
			if err := engine.Start(ctx, engineInstance); err != nil {
				loads[len(loads)-1].LastError = err.Error()
				loads[len(loads)-1].UpdatedAt = time.Now().UTC()
				return c.failStart(id, loads, fmt.Errorf("start service %s replica %d: %w", serviceID, replica, err))
			}
			loads[len(loads)-1].Status = LoadRunning
			loads[len(loads)-1].UpdatedAt = time.Now().UTC()
			if len(instanceSpec.PostStartCommands) > 0 {
				if operator, ok := engine.(ContainerOperator); ok {
					for _, command := range instanceSpec.PostStartCommands {
						fields := strings.Fields(command)
						if len(fields) == 0 {
							continue
						}
						if _, execErr := operator.Exec(ctx, engineInstance, fields); execErr != nil {
							c.store.AppendLog(record.ID, "post-start command failed for %s: %v", serviceID, execErr)
						}
					}
				}
			}
			if err := c.attachApplicationVolumes(id, serviceID, loads[len(loads)-1], service.Mounts); err != nil {
				return c.failStart(id, loads, fmt.Errorf("persist volume attachments for service %s: %w", serviceID, err))
			}
			if _, err := c.store.SetPocketRuntime(id, PocketStarting, loads, ""); err != nil {
				return c.failStart(id, loads, fmt.Errorf("persist running service %s: %w", serviceID, err))
			}
		}
		// A successful engine.Start only proves that the process was launched.
		// Wait for the Item's configured readiness condition before exposing the
		// Pocket as running, so headless callers receive an honest lifecycle
		// result and dependent Items never race an unhealthy provider.
		if err := c.waitForItemHealth(ctx, record.Spec, serviceID, loads); err != nil {
			return c.failStart(id, loads, err)
		}
	}

	if err := c.store.ReplacePocketLoads(id, loads); err != nil {
		return c.failStart(id, loads, fmt.Errorf("persist application pocket loads: %w", err))
	}
	if err := c.gateway.Activate(ctx, record.Plan); err != nil {
		return c.failStart(id, loads, fmt.Errorf("activate application gateway: %w", err))
	}
	return c.store.SetPocketRuntime(id, PocketRunning, loads, "")
}

func (c *PocketController) Update(
	ctx context.Context,
	spec PocketSpec,
	plan PocketPlan,
) (PocketRuntimeRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	previous, err := c.store.GetPocketRuntime(spec.Name)
	if err != nil {
		return PocketRuntimeRecord{}, err
	}
	if previous.Status != PocketRunning {
		return c.store.SavePocket(spec, plan)
	}
	if len(plan.Routes) > 0 || len(previous.Plan.Routes) > 0 {
		return previous, errors.New("rolling update of Xallet gateway routes is not supported yet; stop the application before updating")
	}
	if hasPublishedEndpoints(previous.Spec) || hasPublishedEndpoints(spec) {
		return previous, errors.New("rolling update with fixed published host ports requires an ingress; stop the application before updating")
	}
	if !pocketVolumeTopologyEqual(previous.Spec, spec) {
		return previous, errors.New("rolling update cannot change logical volumes or mounts; stop the application before updating storage")
	}
	rolloutContext, cancel := context.WithTimeout(ctx, pocketRolloutProgressDeadline(spec.Extension.Rollout))
	defer cancel()
	maxSurge, maxUnavailable, err := pocketRolloutLimits(spec.Extension.Rollout)
	if err != nil {
		return previous, err
	}
	rollbackRecord := previous
	activePrevious := previous
	retiredPrevious := []Load{}
	replacements := []Load{}

	record, err := c.store.SavePocket(spec, plan)
	if err != nil {
		return previous, err
	}
	if _, err := c.store.SetPocketDesired(spec.Name, PocketRunning); err != nil {
		return previous, err
	}
	if err := c.ensureVolumes(rolloutContext, record); err != nil {
		return c.rollbackUpdate(ctx, previous, nil, err)
	}
	if err := c.ensureNetworks(rolloutContext, record); err != nil {
		return c.rollbackUpdate(ctx, previous, nil, err)
	}

	order, err := pocketItemOrder(record.Spec)
	if err != nil {
		return c.rollbackUpdate(ctx, previous, nil, err)
	}
	planned := make(map[string]PlannedItem, len(record.Plan.Items))
	for _, service := range record.Plan.Items {
		planned[service.ItemID] = service
	}
	for _, serviceID := range order {
		servicePlan, ok := planned[serviceID]
		if !ok {
			return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("service %s is missing from update plan", serviceID), retiredPrevious)
		}
		engine, ok := c.engines.Get(servicePlan.EngineID)
		if !ok {
			return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("engine adapter %s is unavailable", servicePlan.EngineID), retiredPrevious)
		}
		service := record.Spec.Items[serviceID]
		if err := c.waitForDependencies(rolloutContext, record.Spec, serviceID, replacements); err != nil {
			return c.rollbackUpdate(ctx, rollbackRecord, replacements, err, retiredPrevious)
		}
		if service.Build != nil {
			if err := requireXRIOperation(engine, XRIOperationBuild); err != nil {
				return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("prepare update service %s: %w", serviceID, err), retiredPrevious)
			}
			if err := engine.Build(rolloutContext, service.Image, c.resolveBuild(*service.Build), service.Platform); err != nil {
				return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("build update service %s: %w", serviceID, err), retiredPrevious)
			}
		} else if service.PullPolicy != "never" {
			if err := requireXRIOperation(engine, XRIOperationPull); err != nil {
				return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("prepare update service %s: %w", serviceID, err), retiredPrevious)
			}
			if err := engine.Pull(rolloutContext, service.Image, service.Platform); err != nil {
				return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("pull update service %s: %w", serviceID, err), retiredPrevious)
			}
		}
		secrets, err := c.resolveSecrets(service)
		if err != nil {
			return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("resolve update service %s secrets: %w", serviceID, err), retiredPrevious)
		}
		batchSize := rolloutBatchSize(maxSurge, maxUnavailable, effectiveReplicas(service))
		for firstReplica := 1; firstReplica <= effectiveReplicas(service); firstReplica += batchSize {
			lastReplica := firstReplica + batchSize
			if lastReplica > effectiveReplicas(service)+1 {
				lastReplica = effectiveReplicas(service) + 1
			}
			batch := make([]rolloutReplica, 0, lastReplica-firstReplica)
			for replica := firstReplica; replica < lastReplica; replica++ {
				previousLoad, hasPreviousLoad := pocketLoadForReplica(activePrevious.Loads, serviceID, replica)
				if hasPreviousLoad && maxSurge == 0 && maxUnavailable == 0 {
					return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("rollout cannot replace service %s replica %d with both maxSurge and maxUnavailable set to zero", serviceID, replica), retiredPrevious)
				}
				batch = append(batch, rolloutReplica{ordinal: replica, previous: previousLoad, hasPrevious: hasPreviousLoad})
			}

			// With no surge capacity, retire the old batch first. This is the
			// only interval in which the rollout is allowed to have fewer
			// ready replicas than desired, and the batch is bounded by
			// maxUnavailable.
			if maxSurge == 0 {
				for _, replica := range batch {
					if !replica.hasPrevious {
						continue
					}
					if err := c.stopRolloutLoad(rolloutContext, replica.previous); err != nil {
						return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("retire previous service %s replica %d: %w", serviceID, replica.ordinal, err), retiredPrevious)
					}
					markPocketLoadStatus(&activePrevious, replica.previous.ID, LoadStopped)
					retiredPrevious = append(retiredPrevious, replica.previous)
				}
				if _, err := c.store.SetPocketRuntime(record.ID, PocketStarting, append(append([]Load(nil), activePrevious.Loads...), replacements...), "rolling update"); err != nil {
					return c.rollbackUpdate(ctx, rollbackRecord, replacements, err, retiredPrevious)
				}
			}

			results := c.createRolloutReplicas(rolloutContext, record, serviceID, servicePlan, service, engine, secrets, batch)
			batchLoads := make([]Load, 0, len(results))
			var batchErr error
			for _, result := range results {
				if result.load.ID != "" {
					replacements = append(replacements, result.load)
					batchLoads = append(batchLoads, result.load)
				}
				if result.err != nil && batchErr == nil {
					batchErr = fmt.Errorf("rollout service %s replica %d: %w", serviceID, result.ordinal, result.err)
				}
			}
			if batchErr != nil {
				return c.rollbackUpdate(ctx, rollbackRecord, replacements, batchErr, retiredPrevious)
			}
			for _, instance := range batchLoads {
				if err := c.attachApplicationNetworks(record.ID, serviceID, instance, service.Networks, []string{serviceID}); err != nil {
					return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("persist update network attachments for service %s: %w", serviceID, err), retiredPrevious)
				}
				if err := c.attachApplicationVolumes(record.ID, serviceID, instance, service.Mounts); err != nil {
					return c.rollbackUpdate(ctx, rollbackRecord, replacements, err, retiredPrevious)
				}
			}
			combined := append(append([]Load(nil), activePrevious.Loads...), replacements...)
			if _, err := c.store.SetPocketRuntime(record.ID, PocketStarting, combined, "rolling update"); err != nil {
				return c.rollbackUpdate(ctx, rollbackRecord, replacements, err, retiredPrevious)
			}
			if err := c.waitForItemReplicaHealth(rolloutContext, record.Spec, serviceID, batchLoads); err != nil {
				return c.rollbackUpdate(ctx, rollbackRecord, replacements, err, retiredPrevious)
			}
			// Once every new member in this batch is ready, retire its old
			// counterpart. This maintains maxSurge while preserving the
			// maxUnavailable bound when surge is available.
			if maxSurge > 0 {
				for _, replica := range batch {
					if !replica.hasPrevious {
						continue
					}
					if err := c.stopRolloutLoad(rolloutContext, replica.previous); err != nil {
						return c.rollbackUpdate(ctx, rollbackRecord, replacements, fmt.Errorf("retire previous service %s replica %d: %w", serviceID, replica.ordinal, err), retiredPrevious)
					}
					markPocketLoadStatus(&activePrevious, replica.previous.ID, LoadStopped)
					retiredPrevious = append(retiredPrevious, replica.previous)
				}
			}
			if _, err := c.store.SetPocketRuntime(record.ID, PocketStarting, append(append([]Load(nil), activePrevious.Loads...), replacements...), "rolling update"); err != nil {
				return c.rollbackUpdate(ctx, rollbackRecord, replacements, err, retiredPrevious)
			}
		}
	}

	remaining, cleanupErrors := c.cleanupLoads(rolloutContext, activePrevious.Loads)
	if len(cleanupErrors) > 0 {
		combined := append(remaining, replacements...)
		message := "remove previous revision: " + strings.Join(cleanupErrors, "; ")
		failed, persistErr := c.store.SetPocketRuntime(record.ID, PocketFailed, combined, message)
		if persistErr != nil {
			return PocketRuntimeRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}
	if err := c.detachApplicationVolumes(record.ID, activePrevious.Loads); err != nil {
		return PocketRuntimeRecord{}, err
	}
	if err := c.detachApplicationNetworks(record.ID, activePrevious.Loads); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return c.store.SetPocketRuntime(record.ID, PocketRunning, replacements, "")
}

type rolloutReplica struct {
	ordinal     int
	previous    Load
	hasPrevious bool
}

type rolloutReplicaResult struct {
	ordinal int
	load    Load
	err     error
}

// rolloutBatchSize is deliberately bounded by the declared rollout budget.
// When surge is available it is the maximum number of new Loads that may be
// created before their old counterparts are retired. When surge is zero,
// maxUnavailable is the safe concurrent batch size because the old Loads must
// be stopped first.
func rolloutBatchSize(maxSurge, maxUnavailable, replicas int) int {
	batchSize := maxSurge
	if batchSize == 0 {
		batchSize = maxUnavailable
	}
	if batchSize < 1 {
		batchSize = 1
	}
	if replicas > 0 && batchSize > replicas {
		batchSize = replicas
	}
	return batchSize
}

// createRolloutReplicas performs the provider-facing part of one rollout
// batch concurrently. Durable attachment records are intentionally written by
// the caller after all provider operations complete; otherwise concurrent
// read-modify-write updates could lose another replica's attachment.
func (c *PocketController) createRolloutReplicas(
	ctx context.Context,
	record PocketRuntimeRecord,
	serviceID string,
	servicePlan PlannedItem,
	service PocketItem,
	engine XRI,
	secrets map[string]string,
	batch []rolloutReplica,
) []rolloutReplicaResult {
	results := make([]rolloutReplicaResult, len(batch))
	var waitGroup sync.WaitGroup
	waitGroup.Add(len(batch))
	for index, replica := range batch {
		index, replica := index, replica
		go func() {
			defer waitGroup.Done()
			load, err := c.createRolloutReplica(ctx, record, serviceID, servicePlan, service, engine, secrets, replica.ordinal)
			results[index] = rolloutReplicaResult{ordinal: replica.ordinal, load: load, err: err}
		}()
	}
	waitGroup.Wait()
	sort.Slice(results, func(i, j int) bool { return results[i].ordinal < results[j].ordinal })
	return results
}

func (c *PocketController) createRolloutReplica(
	ctx context.Context,
	record PocketRuntimeRecord,
	serviceID string,
	servicePlan PlannedItem,
	service PocketItem,
	engine XRI,
	secrets map[string]string,
	replica int,
) (Load, error) {
	loadID := pocketLoadID(record.ID, serviceID, replica)
	containerID := containerIDForLoad(loadID)
	instanceSpec := InstanceSpec{
		Name:                 engineRevisionInstanceName(record.ID, serviceID, record.Revision, replica),
		ContainerID:          containerID,
		ApplicationID:        record.ID,
		ServiceID:            serviceID,
		Image:                service.Image,
		Platform:             service.Platform,
		Command:              append([]string(nil), service.Command...),
		Environment:          c.pocketRuntimeRouteEnvironment(record.Plan, serviceID, service.Environment),
		SensitiveEnvironment: c.pocketRuntimeSensitiveEnvironment(record.Plan, serviceID, secrets),
		ExtraHosts:           c.pocketRouteHosts(record.Plan, serviceID),
		Endpoints:            cloneEndpointSpecs(service.Extension.Endpoints),
		Volumes:              c.resolveServiceVolumes(record, service.Volumes, service.Mounts),
		Networks:             c.resolveNetworks(record.ID, service.Networks),
		NetworkAliases:       []string{serviceID},
		Resources:            service.Resources,
		Devices:              append([]DeviceSpec(nil), service.Devices...),
		Health:               cloneContainerHealthSpec(service.Health),
		User:                 service.User,
		WorkingDir:           service.WorkingDir,
		ReadOnly:             service.ReadOnly,
		Init:                 service.Init,
		Privileged:           service.Privileged,
		CapAdd:               append([]string(nil), service.CapAdd...),
		SecurityOpt:          append([]string(nil), service.SecurityOpt...),
		RunArgs:              append([]string(nil), service.RunArgs...),
		PreStartCommands:     append([]string(nil), service.PreStartCommands...),
		PostStartCommands:    append([]string(nil), service.PostStartCommands...),
	}
	if err := requireXRIOperation(engine, XRIOperationCreate); err != nil {
		return Load{}, fmt.Errorf("create update service %s: %w", serviceID, err)
	}
	engineInstance, err := engine.Create(ctx, instanceSpec)
	if err != nil {
		return Load{}, err
	}
	engineInstance.ContainerID = containerID
	load := Load{
		ID:             fmt.Sprintf("%s.%s.r%d.%d", record.ID, serviceID, record.Revision, replica),
		LoadID:         loadID,
		ContainerID:    containerID,
		ServiceID:      serviceID,
		PocketID:       servicePlan.PocketID,
		Replica:        replica,
		EngineID:       engine.ID(),
		EngineNativeID: engineInstance.ID,
		Status:         LoadCreated,
		CreatedAt:      time.Now().UTC(),
		UpdatedAt:      time.Now().UTC(),
	}
	if operator, ok := engine.(ContainerOperator); ok {
		for _, command := range instanceSpec.PreStartCommands {
			fields := strings.Fields(command)
			if len(fields) == 0 {
				continue
			}
			if _, execErr := operator.Exec(ctx, engineInstance, fields); execErr != nil {
				c.store.AppendLog(record.ID, "pre-start command failed for %s: %v", serviceID, execErr)
			}
		}
	}
	if manager, ok := engine.(XNI); ok && len(instanceSpec.Networks) > 1 {
		for _, network := range instanceSpec.Networks[1:] {
			if err := manager.ConnectNetwork(ctx, engineInstance, network, instanceSpec.NetworkAliases); err != nil {
				return load, err
			}
		}
	}
	if err := requireXRIOperation(engine, XRIOperationStart); err != nil {
		return load, fmt.Errorf("start update service %s: %w", serviceID, err)
	}
	if err := engine.Start(ctx, engineInstance); err != nil {
		return load, err
	}
	load.Status = LoadRunning
	load.UpdatedAt = time.Now().UTC()
	if operator, ok := engine.(ContainerOperator); ok {
		for _, command := range instanceSpec.PostStartCommands {
			fields := strings.Fields(command)
			if len(fields) == 0 {
				continue
			}
			if _, execErr := operator.Exec(ctx, engineInstance, fields); execErr != nil {
				c.store.AppendLog(record.ID, "post-start command failed for %s: %v", serviceID, execErr)
			}
		}
	}
	return load, nil
}

func (c *PocketController) rollbackUpdate(
	ctx context.Context,
	previous PocketRuntimeRecord,
	replacements []Load,
	cause error,
	retired ...[]Load,
) (PocketRuntimeRecord, error) {
	cleanupContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), rolloutRollbackDeadline)
	defer cancel()
	_, cleanupErrors := c.cleanupLoads(cleanupContext, replacements)
	if err := c.detachApplicationVolumes(previous.ID, replacements); err != nil {
		cleanupErrors = append(cleanupErrors, "detach replacement volumes: "+err.Error())
	}
	if err := c.detachApplicationNetworks(previous.ID, replacements); err != nil {
		cleanupErrors = append(cleanupErrors, "detach replacement networks: "+err.Error())
	}
	if len(retired) > 0 {
		if restartErrors := c.restartRolloutLoads(cleanupContext, retired[0]); len(restartErrors) > 0 {
			cleanupErrors = append(cleanupErrors, restartErrors...)
		}
	}
	if _, err := c.store.SavePocket(previous.Spec, previous.Plan); err != nil {
		return PocketRuntimeRecord{}, errors.Join(cause, err)
	}
	message := cause.Error()
	if errors.Is(cause, context.DeadlineExceeded) || errors.Is(cause, errPocketReadinessDeadline) {
		message = "pocket rollout progress deadline exceeded"
	}
	if len(cleanupErrors) > 0 {
		message += "; rollback: " + strings.Join(cleanupErrors, "; ")
	}
	record, err := c.store.SetPocketRuntime(previous.ID, PocketRunning, previous.Loads, "")
	if err != nil {
		return PocketRuntimeRecord{}, errors.Join(errors.New(message), err)
	}
	return record, errors.New(message)
}

func hasPublishedEndpoints(spec PocketSpec) bool {
	for _, service := range spec.Items {
		for _, endpoint := range service.Extension.Endpoints {
			if endpoint.Published > 0 {
				return true
			}
		}
	}
	return false
}

func (c *PocketController) Observe(ctx context.Context, id string) (PocketRuntimeRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	record, err := c.store.GetPocketRuntime(id)
	if err != nil {
		return PocketRuntimeRecord{}, err
	}
	return c.observeLocked(ctx, record)
}

func (c *PocketController) observeLocked(ctx context.Context, record PocketRuntimeRecord) (PocketRuntimeRecord, error) {
	var err error
	record, err = c.ensureGateway(ctx, record)
	if err != nil {
		return record, err
	}
	if len(record.Loads) == 0 {
		if err := c.store.ReplacePocketLoads(record.ID, nil); err != nil {
			return PocketRuntimeRecord{}, err
		}
		return c.store.SetPocketRuntime(record.ID, PocketStopped, []Load{}, "")
	}
	observed := make([]Load, 0, len(record.Loads))
	failures := []string{}
	for _, instance := range record.Loads {
		if _, ok := c.engines.Get(instance.EngineID); !ok {
			instance.Status = LoadFailed
			instance.LastError = "engine adapter is unavailable"
			observed = append(observed, instance)
			failures = append(failures, instance.ServiceID+": engine adapter is unavailable")
		}
	}
	states, probeErr := c.probeLoads(ctx, "", record.Loads)
	probeIndex := 0
	for _, instance := range record.Loads {
		if _, ok := c.engines.Get(instance.EngineID); !ok {
			continue
		}
		state := states[probeIndex]
		probeIndex++
		if probeErr != nil {
			instance.Status = LoadFailed
			instance.LastError = probeErr.Error()
			observed = append(observed, instance)
			failures = append(failures, instance.ServiceID+": "+probeErr.Error())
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
			instance.Status = LoadRunning
			service := record.Spec.Items[instance.ServiceID]
			if service.Health != nil && !state.Healthy {
				reason := "container health is " + state.Health
				if state.Health == "" {
					reason = "container health is unavailable"
				}
				instance.LastError = reason
				failures = append(failures, instance.ServiceID+": "+reason)
			}
		} else {
			instance.Status = LoadStopped
			failures = append(failures, instance.ServiceID+": container is "+state.Status)
		}
		observed = append(observed, instance)
	}
	if len(failures) == 0 && len(observed) == len(record.Loads) {
		return c.store.SetPocketRuntime(record.ID, PocketRunning, observed, "")
	}
	message := strings.Join(failures, "; ")
	failed, err := c.store.SetPocketRuntime(record.ID, PocketFailed, observed, message)
	if err != nil {
		return PocketRuntimeRecord{}, err
	}
	return failed, errors.New(message)
}

func (c *PocketController) ensureGateway(ctx context.Context, record PocketRuntimeRecord) (PocketRuntimeRecord, error) {
	if len(record.Plan.Routes) == 0 {
		return record, nil
	}
	active, err := c.gateway.Has(ctx, record.ID)
	if err != nil {
		return record, err
	}
	if active {
		if err := c.gateway.Activate(ctx, record.Plan); err != nil {
			return record, fmt.Errorf("refresh application gateway permits: %w", err)
		}
		if err := c.refreshRouteLeases(record); err != nil {
			return record, fmt.Errorf("renew route leases: %w", err)
		}
		return record, nil
	}
	prepared, err := c.gateway.Prepare(ctx, record.Plan)
	if err != nil {
		return record, err
	}
	updated, err := c.store.SetPocketPlan(record.ID, prepared)
	if err != nil {
		_ = c.gateway.Stop(ctx, record.ID)
		return record, err
	}
	if err := c.refreshRouteLeases(updated); err != nil {
		_ = c.gateway.Stop(ctx, record.ID)
		return record, fmt.Errorf("publish route leases: %w", err)
	}
	if err := c.gateway.Activate(ctx, updated.Plan); err != nil {
		_ = c.gateway.Stop(ctx, record.ID)
		return record, fmt.Errorf("activate application gateway: %w", err)
	}
	return updated, nil
}

func (c *PocketController) Down(ctx context.Context, id string) (PocketRuntimeRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, err := c.store.GetPocketRuntime(id)
	if err != nil {
		return PocketRuntimeRecord{}, err
	}
	if err := c.releaseRouteLeases(id); err != nil {
		return PocketRuntimeRecord{}, err
	}
	if len(record.Plan.Routes) > 0 {
		if err := c.gateway.Stop(ctx, id); err != nil {
			return PocketRuntimeRecord{}, fmt.Errorf("stop application gateway: %w", err)
		}
	}
	if len(record.Loads) == 0 {
		if networkErrors := c.cleanupNetworks(ctx, record); len(networkErrors) > 0 {
			return c.store.SetPocketRuntime(id, PocketFailed, []Load{}, strings.Join(networkErrors, "; "))
		}
		if volumeErrors := c.cleanupVolumes(ctx, record); len(volumeErrors) > 0 {
			return c.store.SetPocketRuntime(id, PocketFailed, []Load{}, strings.Join(volumeErrors, "; "))
		}
		if _, err := c.store.SetPocketPlan(id, resetApplicationRouteRuntime(record.Plan)); err != nil {
			return PocketRuntimeRecord{}, err
		}
		return c.store.SetPocketRuntime(id, PocketStopped, []Load{}, "")
	}
	if _, err := c.store.SetPocketRuntime(id, PocketStopping, record.Loads, ""); err != nil {
		return PocketRuntimeRecord{}, err
	}
	remaining, cleanupErrors := c.cleanupLoads(ctx, record.Loads)
	if len(cleanupErrors) > 0 {
		message := strings.Join(cleanupErrors, "; ")
		failed, persistErr := c.store.SetPocketRuntime(id, PocketFailed, remaining, message)
		if persistErr != nil {
			return PocketRuntimeRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}
	if err := c.detachApplicationNetworks(id, record.Loads); err != nil {
		failed, persistErr := c.store.SetPocketRuntime(id, PocketFailed, []Load{}, err.Error())
		if persistErr != nil {
			return PocketRuntimeRecord{}, errors.Join(err, persistErr)
		}
		return failed, err
	}
	if networkErrors := c.cleanupNetworks(ctx, record); len(networkErrors) > 0 {
		message := strings.Join(networkErrors, "; ")
		failed, persistErr := c.store.SetPocketRuntime(id, PocketFailed, []Load{}, message)
		if persistErr != nil {
			return PocketRuntimeRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}
	if volumeErrors := c.cleanupVolumes(ctx, record); len(volumeErrors) > 0 {
		message := strings.Join(volumeErrors, "; ")
		failed, persistErr := c.store.SetPocketRuntime(id, PocketFailed, []Load{}, message)
		if persistErr != nil {
			return PocketRuntimeRecord{}, errors.Join(errors.New(message), persistErr)
		}
		return failed, errors.New(message)
	}
	if _, err := c.store.SetPocketPlan(id, resetApplicationRouteRuntime(record.Plan)); err != nil {
		return PocketRuntimeRecord{}, err
	}
	if err := c.store.ReplacePocketLoads(id, nil); err != nil {
		return PocketRuntimeRecord{}, err
	}
	return c.store.SetPocketRuntime(id, PocketStopped, []Load{}, "")
}

func (c *PocketController) Logs(ctx context.Context, id, serviceID string, tail int) (string, error) {
	record, err := c.store.GetPocketRuntime(id)
	if err != nil {
		return "", err
	}
	for _, instance := range record.Loads {
		if instance.ServiceID != serviceID {
			continue
		}
		engine, ok := c.engines.Get(instance.EngineID)
		if !ok {
			return "", fmt.Errorf("engine adapter %s is unavailable", instance.EngineID)
		}
		return engine.Logs(ctx, engineInstanceForLoad(instance), tail)
	}
	return "", fmt.Errorf("service instance %s not found", serviceID)
}

func (c *PocketController) Exec(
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
	return operator.Exec(ctx, engineInstanceForLoad(instance), command)
}

func (c *PocketController) Stats(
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
	return operator.Stats(ctx, engineInstanceForLoad(instance))
}

func (c *PocketController) GatewayRoutes(id string) ([]PocketGatewayRouteView, error) {
	record, err := c.store.GetPocketRuntime(id)
	if err != nil {
		return nil, err
	}
	routes := make([]PocketGatewayRouteView, 0, len(record.Plan.Routes))
	for _, route := range record.Plan.Routes {
		stats, err := c.gateway.Stats(context.Background(), id, route.ToService, route.Endpoint)
		if err != nil {
			return nil, err
		}
		routes = append(routes, PocketGatewayRouteView{
			PlannedRoute: route,
			Stats:        stats,
		})
	}
	return routes, nil
}

func (c *PocketController) applicationInstance(
	id string,
	instanceID string,
) (Load, ContainerEngine, error) {
	record, err := c.store.GetPocketRuntime(id)
	if err != nil {
		return Load{}, nil, err
	}
	for _, instance := range record.Loads {
		if instance.ID != instanceID && instance.EngineNativeID != instanceID {
			continue
		}
		engine, ok := c.engines.Get(instance.EngineID)
		if !ok {
			return Load{}, nil, fmt.Errorf("engine adapter %s is unavailable", instance.EngineID)
		}
		return instance, engine, nil
	}
	return Load{}, nil, fmt.Errorf("application instance %s not found", instanceID)
}

func (c *PocketController) failStart(
	id string,
	loads []Load,
	cause error,
) (PocketRuntimeRecord, error) {
	if record, err := c.store.GetPocketRuntime(id); err == nil {
		_, _ = c.store.SetPocketPlan(id, resetApplicationRouteRuntime(record.Plan))
	}
	rollbackContext, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if record, err := c.store.GetPocketRuntime(id); err == nil && len(record.Plan.Routes) > 0 {
		_ = c.gateway.Stop(rollbackContext, id)
	}
	remaining, cleanupErrors := c.cleanupLoads(rollbackContext, loads)
	if record, err := c.store.GetPocketRuntime(id); err == nil {
		if detachErr := c.detachApplicationNetworks(id, loads); detachErr != nil {
			cleanupErrors = append(cleanupErrors, "detach network attachments: "+detachErr.Error())
		}
		cleanupErrors = append(cleanupErrors, c.cleanupNetworks(rollbackContext, record)...)
		cleanupErrors = append(cleanupErrors, c.cleanupVolumes(rollbackContext, record)...)
	}
	message := cause.Error()
	if len(cleanupErrors) > 0 {
		message += "; rollback: " + strings.Join(cleanupErrors, "; ")
	}
	record, persistErr := c.store.SetPocketRuntime(id, PocketFailed, remaining, message)
	if persistErr != nil {
		return PocketRuntimeRecord{}, errors.Join(cause, persistErr)
	}
	return record, errors.New(message)
}

func (c *PocketController) cleanupLoads(
	ctx context.Context,
	loads []Load,
) ([]Load, []string) {
	remaining := []Load{}
	failures := []string{}
	for index := len(loads) - 1; index >= 0; index-- {
		instance := loads[index]
		engine, ok := c.engines.Get(instance.EngineID)
		if !ok {
			instance.Status = LoadFailed
			instance.LastError = "engine adapter is unavailable"
			instance.UpdatedAt = time.Now().UTC()
			remaining = append(remaining, instance)
			failures = append(failures, fmt.Sprintf("%s: engine adapter %s is unavailable", instance.ServiceID, instance.EngineID))
			continue
		}
		engineInstance := engineInstanceForLoad(instance)
		exists := true
		if err := requireXRIOperation(engine, XRIOperationObserve); err != nil {
			instance.Status = LoadFailed
			instance.LastError = err.Error()
			instance.UpdatedAt = time.Now().UTC()
			remaining = append(remaining, instance)
			failures = append(failures, fmt.Sprintf("inspect %s: %v", instance.ServiceID, err))
			continue
		}
		if state, inspectErr := engine.Inspect(ctx, engineInstance); inspectErr == nil && !state.Exists {
			// The container was removed outside Xallet (e.g. `docker rm`,
			// OrbStack reset). Nothing left to stop or remove; treat as
			// cleaned so a fresh start is not blocked by a ghost record.
			exists = false
			instance.Status = LoadStopped
			instance.LastError = ""
			instance.UpdatedAt = time.Now().UTC()
		} else if instance.Status == LoadRunning {
			if err := requireXRIOperation(engine, XRIOperationStop); err != nil {
				instance.LastError = err.Error()
				instance.UpdatedAt = time.Now().UTC()
				remaining = append(remaining, instance)
				failures = append(failures, fmt.Sprintf("stop %s: %v", instance.ServiceID, err))
				continue
			}
			if err := engine.Stop(ctx, engineInstance, 10); err != nil {
				instance.LastError = err.Error()
				instance.UpdatedAt = time.Now().UTC()
				remaining = append(remaining, instance)
				failures = append(failures, fmt.Sprintf("stop %s: %v", instance.ServiceID, err))
				continue
			}
			instance.Status = LoadStopped
			instance.LastError = ""
			instance.UpdatedAt = time.Now().UTC()
		}
		if exists {
			if err := requireXRIOperation(engine, XRIOperationRemove); err != nil {
				instance.LastError = err.Error()
				instance.UpdatedAt = time.Now().UTC()
				remaining = append(remaining, instance)
				failures = append(failures, fmt.Sprintf("remove %s: %v", instance.ServiceID, err))
				continue
			}
			if err := engine.Remove(ctx, engineInstance); err != nil {
				instance.LastError = err.Error()
				instance.UpdatedAt = time.Now().UTC()
				remaining = append(remaining, instance)
				failures = append(failures, fmt.Sprintf("remove %s: %v", instance.ServiceID, err))
			}
		}
	}
	sort.Slice(remaining, func(i, j int) bool {
		return remaining[i].ServiceID < remaining[j].ServiceID
	})
	return remaining, failures
}

func (c *PocketController) stopRolloutLoad(ctx context.Context, load Load) error {
	if load.Status != LoadRunning {
		return nil
	}
	engine, ok := c.engines.Get(load.EngineID)
	if !ok {
		return fmt.Errorf("engine adapter %s is unavailable", load.EngineID)
	}
	if err := requireXRIOperation(engine, XRIOperationStop); err != nil {
		return err
	}
	if err := engine.Stop(ctx, engineInstanceForLoad(load), 10); err != nil {
		return err
	}
	return nil
}

func (c *PocketController) restartRolloutLoads(ctx context.Context, loads []Load) []string {
	errorsFound := []string{}
	for _, load := range loads {
		engine, ok := c.engines.Get(load.EngineID)
		if !ok {
			errorsFound = append(errorsFound, fmt.Sprintf("restart %s: engine adapter %s is unavailable", load.ServiceID, load.EngineID))
			continue
		}
		if err := requireXRIOperation(engine, XRIOperationStart); err != nil {
			errorsFound = append(errorsFound, fmt.Sprintf("restart %s: %v", load.ServiceID, err))
			continue
		}
		if err := engine.Start(ctx, engineInstanceForLoad(load)); err != nil {
			errorsFound = append(errorsFound, fmt.Sprintf("restart %s: %v", load.ServiceID, err))
		}
	}
	return errorsFound
}

func pocketLoadForReplica(loads []Load, serviceID string, replica int) (Load, bool) {
	for _, load := range loads {
		if load.ServiceID == serviceID && load.Replica == replica {
			return load, true
		}
	}
	return Load{}, false
}

func markPocketLoadStatus(record *PocketRuntimeRecord, loadID string, status LoadStatus) {
	if record == nil {
		return
	}
	for index := range record.Loads {
		if record.Loads[index].ID == loadID {
			record.Loads[index].Status = status
			record.Loads[index].UpdatedAt = time.Now().UTC()
			return
		}
	}
}

// cleanupResidualContainers removes any engine containers still labelled for
// this application that are not present in the persisted record. These arise
// from crashes or interrupted starts and can hold published ports, so they
// must be swept before a fresh start can program external connectivity.
func (c *PocketController) cleanupResidualContainers(ctx context.Context, record PocketRuntimeRecord) []string {
	known := make(map[string]bool, len(record.Loads))
	selectedEngines := make(map[EngineID]bool)
	for _, instance := range record.Loads {
		known[instance.EngineNativeID] = true
		if instance.EngineID != "" {
			selectedEngines[instance.EngineID] = true
		}
	}
	for _, item := range record.Plan.Items {
		if item.EngineID != "" {
			selectedEngines[item.EngineID] = true
		}
	}
	for _, item := range record.Spec.Items {
		if item.Extension.Engine.Pin != "" {
			selectedEngines[item.Extension.Engine.Pin] = true
		}
	}
	failures := []string{}
	for _, engine := range c.engines.List() {
		// A Pocket pinned to one engine must remain operable when another
		// installed engine is stopped. Inspect all engines only when the
		// record has no placement information (legacy/unplanned state).
		if len(selectedEngines) > 0 && !selectedEngines[engine.ID()] {
			continue
		}
		lister, ok := engine.(PocketContainerLister)
		if !ok {
			continue
		}
		ids, err := lister.ListPocketContainers(ctx, record.ID)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", engine.ID(), err))
			continue
		}
		for _, id := range ids {
			if known[id] {
				continue
			}
			if err := removeOrphanContainer(ctx, engine, id); err != nil {
				failures = append(failures, err.Error())
			}
		}
	}
	return failures
}

func (c *PocketController) waitForDependencies(
	ctx context.Context,
	spec PocketSpec,
	serviceID string,
	loads []Load,
) error {
	dependencies := spec.Items[serviceID].DependsOn
	for dependencyID, policy := range dependencies {
		condition := dependencyCondition(policy.Condition)
		if condition == dependencyConditionNone {
			continue
		}
		dependency := spec.Items[dependencyID]
		if condition == dependencyConditionHealthy && dependency.Health == nil {
			// Images may not expose an engine-level health check. Preserve
			// dependency ordering and treat a started dependency as ready.
			continue
		}
		deadline := time.Now().Add(serviceStartupDeadline(dependency, policy.Condition))
		if err := c.waitForItem(ctx, spec, dependencyID, loads, readinessForCondition(condition), deadline); err != nil {
			return fmt.Errorf("dependency %s: %w", dependencyID, err)
		}
	}
	return nil
}

func (c *PocketController) waitForItemHealth(
	ctx context.Context,
	spec PocketSpec,
	serviceID string,
	loads []Load,
) error {
	service := spec.Items[serviceID]
	ready := readinessRunningAndHealthy
	if policy := service.Startup; policy != nil && policy.Condition == "service_started" {
		ready = readinessRunning
	}
	if service.Health == nil {
		ready = readinessRunning
	}
	deadline := time.Now().Add(serviceStartupDeadline(service, ""))
	return c.waitForItem(ctx, spec, serviceID, loads, ready, deadline)
}

func (c *PocketController) waitForItemReplicaHealth(
	ctx context.Context,
	spec PocketSpec,
	serviceID string,
	loads []Load,
) error {
	service := spec.Items[serviceID]
	ready := readinessRunningAndHealthy
	if policy := service.Startup; policy != nil && policy.Condition == "service_started" {
		ready = readinessRunning
	}
	if service.Health == nil {
		ready = readinessRunning
	}
	deadline := time.Now().Add(serviceStartupDeadline(service, ""))
	return c.waitForItemCount(ctx, spec, serviceID, loads, len(loads), ready, deadline)
}

// waitForItem polls the running state of a service's replicas until every
// replica satisfies ready, probing concurrently within a bounded window.
func (c *PocketController) waitForItem(
	ctx context.Context,
	spec PocketSpec,
	serviceID string,
	loads []Load,
	ready func(EngineInstanceState) bool,
	deadline time.Time,
) error {
	return c.waitForItemCount(ctx, spec, serviceID, loads, effectiveReplicas(spec.Items[serviceID]), ready, deadline)
}

func (c *PocketController) waitForItemCount(
	ctx context.Context,
	spec PocketSpec,
	serviceID string,
	loads []Load,
	target int,
	ready func(EngineInstanceState) bool,
	deadline time.Time,
) error {
	readinessContext, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	deadlineError := func() error {
		return fmt.Errorf("%w: service %s did not become ready before startup deadline", errPocketReadinessDeadline, serviceID)
	}
	for {
		if err := readinessContext.Err(); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return deadlineError()
			}
			return err
		}
		states, err := c.probeLoads(readinessContext, serviceID, loads)
		if err != nil {
			if errors.Is(readinessContext.Err(), context.DeadlineExceeded) {
				return deadlineError()
			}
			return err
		}
		readyCount := 0
		for _, state := range states {
			if ready(state) {
				readyCount++
			}
		}
		if readyCount == target && len(states) == target {
			return nil
		}
		select {
		case <-readinessContext.Done():
			if errors.Is(readinessContext.Err(), context.DeadlineExceeded) {
				return deadlineError()
			}
			return readinessContext.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// probeLoads inspects the engine state for every replica of serviceID (or
// every instance when serviceID is empty) using a bounded amount of
// parallelism. It returns one state per matching instance in original order.
// A nil probeErr means every engine was reachable; individual probe
// failures are surfaced via the returned error for simpler bounded callers.
func (c *PocketController) probeLoads(
	ctx context.Context,
	serviceID string,
	loads []Load,
) ([]EngineInstanceState, error) {
	replicas := make([]Load, 0, len(loads))
	for _, instance := range loads {
		if serviceID != "" && instance.ServiceID != serviceID {
			continue
		}
		replicas = append(replicas, instance)
	}
	states := make([]EngineInstanceState, len(replicas))
	errs := make([]error, len(replicas))
	var wg sync.WaitGroup
	semaphore := make(chan struct{}, probeConcurrency)
	for index := range replicas {
		engine, ok := c.engines.Get(replicas[index].EngineID)
		if !ok {
			errs[index] = fmt.Errorf("engine %s unavailable", replicas[index].EngineID)
			continue
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case semaphore <- struct{}{}:
		}
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			defer func() { <-semaphore }()
			if err := requireXRIOperation(engine, XRIOperationObserve); err != nil {
				errs[index] = err
				return
			}
			state, err := engine.Inspect(ctx, engineInstanceForLoad(replicas[index]))
			if err != nil {
				errs[index] = err
				return
			}
			states[index] = state
		}(index)
	}
	wg.Wait()
	return states, errors.Join(errs...)
}

func dependencyCondition(condition string) dependencyConditionKind {
	switch condition {
	case "service_started":
		return dependencyConditionStarted
	case "service_healthy":
		return dependencyConditionHealthy
	default:
		return dependencyConditionNone
	}
}

func readinessForCondition(kind dependencyConditionKind) func(EngineInstanceState) bool {
	switch kind {
	case dependencyConditionStarted:
		return readinessRunning
	default:
		return readinessRunningAndHealthy
	}
}

func serviceStartupDeadline(service PocketItem, condition string) time.Duration {
	if service.Startup != nil && service.Startup.DeadlineSeconds > 0 {
		return time.Duration(service.Startup.DeadlineSeconds) * time.Second
	}
	if health := service.Health; health != nil {
		return healthWaitLimit(health)
	}
	return defaultStartupDeadline
}

func pocketRolloutProgressDeadline(policy PocketRolloutPolicy) time.Duration {
	seconds := policy.ProgressDeadlineSeconds
	if seconds <= 0 {
		seconds = DefaultPocketRolloutDeadlineSeconds
	}
	return time.Duration(seconds) * time.Second
}

func pocketRolloutLimits(policy PocketRolloutPolicy) (maxSurge, maxUnavailable int, err error) {
	maxSurge = 1
	if policy.MaxSurge != nil {
		maxSurge = *policy.MaxSurge
	}
	if policy.MaxUnavailable != nil {
		maxUnavailable = *policy.MaxUnavailable
	}
	if maxSurge < 0 || maxUnavailable < 0 || maxSurge > MaxPocketRolloutReplicas || maxUnavailable > MaxPocketRolloutReplicas {
		return 0, 0, fmt.Errorf("rollout maxSurge and maxUnavailable must be between 0 and %d", MaxPocketRolloutReplicas)
	}
	return maxSurge, maxUnavailable, nil
}

func readinessRunningAndHealthy(state EngineInstanceState) bool {
	return state.Running && state.Healthy
}

func readinessRunning(state EngineInstanceState) bool {
	return state.Running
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

func pocketItemOrder(spec PocketSpec) ([]string, error) {
	ids := sortedItemIDs(spec.Items)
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
		dependencies := make([]string, 0, len(spec.Items[id].DependsOn))
		for dependency := range spec.Items[id].DependsOn {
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

// containerIDForLoad derives the stable Xallet Container identity from the
// canonical Load identity. The Manager may return a different native ID, but
// that provider identity never replaces this graph identity.
func containerIDForLoad(loadID string) string {
	loadID = strings.TrimSpace(loadID)
	if loadID == "" {
		return ""
	}
	return "container:xallet/load/" + runtimeIdentifierSegment(loadID)
}

func engineInstanceForLoad(load Load) EngineInstance {
	containerID := strings.TrimSpace(load.ContainerID)
	if containerID == "" {
		containerID = containerIDForLoad(load.LoadID)
	}
	return EngineInstance{ID: load.EngineNativeID, EngineID: load.EngineID, ContainerID: containerID}
}

func (c *PocketController) resolveBuild(build ImageBuildSpec) ImageBuildSpec {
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

func (c *PocketController) resolveVolumes(applicationID string, volumes []VolumeSpec) []VolumeSpec {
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

func (c *PocketController) resolveServiceVolumes(
	record PocketRuntimeRecord,
	legacy []VolumeSpec,
	mounts []PocketVolumeMount,
) []VolumeSpec {
	resolved := c.resolveVolumes(record.ID, legacy)
	for _, mount := range mounts {
		volume, ok := pocketVolumeByManifestID(record, mount.Volume)
		if !ok {
			continue
		}
		spec := VolumeSpec{Target: mount.Target, ReadOnly: mount.ReadOnly}
		if volume.Driver == "engine-local" {
			spec.Source = managedApplicationVolumeName(volume.ID)
			spec.Type = "named"
		} else {
			spec.Source = c.pocketVolumePath(volume.ID)
			spec.Type = "bind"
		}
		resolved = append(resolved, spec)
	}
	return resolved
}

func (c *PocketController) xalletVolumePath(applicationID, source string) string {
	return filepath.Join(c.root, ".xallet", "storage", "applications", applicationID, source)
}

func (c *PocketController) pocketVolumePath(id string) string {
	return filepath.Join(c.root, ".xallet", "storage", "volumes", id)
}

func pocketRouteEnvironment(plan PocketPlan, serviceID string, environment map[string]string) map[string]string {
	resolved := cloneStringMap(environment)
	for _, route := range plan.Routes {
		if route.FromService == serviceID {
			resolved[route.Environment] = route.URL
		}
	}
	return resolved
}

func (c *PocketController) pocketRuntimeRouteEnvironment(plan PocketPlan, serviceID string, environment map[string]string) map[string]string {
	return pocketRouteEnvironment(plan, serviceID, environment)
}

func (c *PocketController) pocketRuntimeSensitiveEnvironment(plan PocketPlan, serviceID string, environment map[string]string) map[string]string {
	resolved := cloneStringMap(environment)
	for key, value := range c.peerRouteItemRuntime(plan.PocketID, serviceID).SensitiveEnvironment {
		resolved[key] = value
	}
	return resolved
}

func (c *PocketController) pocketRouteHosts(plan PocketPlan, serviceID string) map[string]string {
	hosts := map[string]string{}
	for _, route := range plan.Routes {
		if route.FromService == serviceID {
			hosts[route.Hostname] = "host-gateway"
		}
	}
	for hostname, target := range c.peerRouteItemRuntime(plan.PocketID, serviceID).Hosts {
		hosts[hostname] = target
	}
	return hosts
}

func (c *PocketController) resolveNetworks(applicationID string, networks []string) []string {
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

func (c *PocketController) ensureNetworks(ctx context.Context, record PocketRuntimeRecord) error {
	networks := append([]PocketNetworkRecord(nil), record.Networks...)
	if len(networks) == 0 && len(record.Spec.Networks) > 0 {
		networks = reconcilePocketNetworkRecords(record.ID, nil, record.Spec, record.Plan, time.Now().UTC())
	}
	if len(networks) == 0 {
		return nil
	}
	for index := range networks {
		network := &networks[index]
		network.LastError = ""
		engineIDs := plannedNetworkEngineIDs(record.Spec, record.Plan, network.ManifestID)
		network.EngineIDs = append([]EngineID(nil), engineIDs...)
		if network.NativeNames == nil {
			network.NativeNames = map[string]string{}
		}
		for _, engineID := range engineIDs {
			engine, ok := c.engines.Get(engineID)
			if !ok {
				network.Status, network.LastError = PocketNetworkFailed, fmt.Sprintf("engine adapter %s is unavailable", engineID)
				_, _ = c.store.SetPocketNetworks(record.ID, networks)
				return errors.New(network.LastError)
			}
			manager, ok := engine.(XNI)
			if !ok {
				network.Status, network.LastError = PocketNetworkFailed, fmt.Sprintf("engine %s does not support application networks", engineID)
				_, _ = c.store.SetPocketNetworks(record.ID, networks)
				return errors.New(network.LastError)
			}
			spec := normalizePocketNetworkSpec(record.Spec.Networks[network.ManifestID])
			spec.Labels = cloneStringMap(spec.Labels)
			spec.Labels["co.xallet.application"] = record.ID
			nativeName := managedNetworkName(record.ID, network.ManifestID)
			if err := manager.EnsureNetwork(ctx, nativeName, spec); err != nil {
				network.Status, network.LastError = PocketNetworkFailed, fmt.Sprintf("ensure network %s on %s: %v", network.ManifestID, engineID, err)
				_, _ = c.store.SetPocketNetworks(record.ID, networks)
				return errors.New(network.LastError)
			}
			network.NativeNames[string(engineID)] = nativeName
		}
		if len(network.Attachments) == 0 {
			network.Status = PocketNetworkReady
		} else {
			network.Status = PocketNetworkAttached
		}
		network.UpdatedAt = time.Now().UTC()
	}
	_, err := c.store.SetPocketNetworks(record.ID, networks)
	return err
}

func (c *PocketController) cleanupNetworks(ctx context.Context, record PocketRuntimeRecord) []string {
	failures := []string{}
	networks := append([]PocketNetworkRecord(nil), record.Networks...)
	if len(networks) == 0 && len(record.Spec.Networks) > 0 {
		networks = reconcilePocketNetworkRecords(record.ID, nil, record.Spec, record.Plan, time.Now().UTC())
	}
	for index := len(networks) - 1; index >= 0; index-- {
		network := &networks[index]
		networkFailed := false
		engineIDs := append([]EngineID(nil), network.EngineIDs...)
		if len(engineIDs) == 0 {
			engineIDs = plannedNetworkEngineIDs(record.Spec, record.Plan, network.ManifestID)
		}
		for _, engineID := range engineIDs {
			engine, ok := c.engines.Get(engineID)
			if !ok {
				failures = append(failures, fmt.Sprintf("remove network %s: engine %s unavailable", network.ManifestID, engineID))
				networkFailed = true
				continue
			}
			manager, ok := engine.(XNI)
			if !ok {
				failures = append(failures, fmt.Sprintf("remove network %s: engine %s does not support application networks", network.ManifestID, engineID))
				networkFailed = true
				continue
			}
			nativeName := managedNetworkName(record.ID, network.ManifestID)
			if name := network.NativeNames[string(engineID)]; name != "" {
				nativeName = name
			}
			if err := manager.RemoveNetwork(ctx, nativeName); err != nil {
				failures = append(failures, fmt.Sprintf("remove network %s on %s: %v", network.ManifestID, engineID, err))
				networkFailed = true
			}
		}
		network.Attachments = []PocketNetworkAttachment{}
		if networkFailed {
			network.Status = PocketNetworkFailed
			network.LastError = "network release failed"
		} else {
			network.EngineIDs = []EngineID{}
			network.NativeNames = map[string]string{}
			network.Status = PocketNetworkReleased
			network.LastError = ""
		}
		network.UpdatedAt = time.Now().UTC()
	}
	if _, err := c.store.SetPocketNetworks(record.ID, networks); err != nil {
		failures = append(failures, "persist network release: "+err.Error())
	}
	return failures
}

func (c *PocketController) ensureVolumes(ctx context.Context, record PocketRuntimeRecord) error {
	volumeRecords := append([]PocketVolumeRecord(nil), record.Volumes...)
	for index := range volumeRecords {
		volume := &volumeRecords[index]
		volume.LastError = ""
		switch volume.Driver {
		case "xallet-local":
			path := c.pocketVolumePath(volume.ID)
			if err := c.localXSI.EnsureVolume(ctx, path, map[string]string{"co.xallet.volume.id": volume.ID}); err != nil {
				volume.Status, volume.LastError = PocketVolumeFailed, err.Error()
				_, _ = c.store.SetPocketVolumes(record.ID, volumeRecords)
				return fmt.Errorf("prepare Xallet volume %s: %w", volume.ManifestID, err)
			}
			volume.HostPath = path
			volume.EngineID = ""
			volume.EngineName = ""
			if len(volume.Attachments) == 0 {
				volume.Status = PocketVolumeReady
			}
		case "engine-local":
			engineIDs := plannedVolumeEngineIDs(record.Plan, volume.ManifestID)
			if len(engineIDs) == 0 {
				volume.Status = PocketVolumePlanned
				continue
			}
			if volume.EngineID != "" && volume.EngineID != engineIDs[0] && volume.Status != PocketVolumeReleased {
				return fmt.Errorf(
					"volume %s is owned by engine %s and cannot move to %s without export/import",
					volume.ManifestID, volume.EngineID, engineIDs[0],
				)
			}
			engine, ok := c.engines.Get(engineIDs[0])
			if !ok {
				return fmt.Errorf("engine adapter %s is unavailable", engineIDs[0])
			}
			manager, ok := engine.(XSI)
			if !ok {
				return fmt.Errorf("engine %s does not support managed volumes", engineIDs[0])
			}
			name := managedApplicationVolumeName(volume.ID)
			labels := map[string]string{
				"co.xallet.application": record.ID,
				"co.xallet.volume.id":   volume.ID,
				"co.xallet.volume.name": volume.ManifestID,
			}
			if err := manager.EnsureVolume(ctx, name, labels); err != nil {
				volume.Status, volume.LastError = PocketVolumeFailed, err.Error()
				_, _ = c.store.SetPocketVolumes(record.ID, volumeRecords)
				return fmt.Errorf("ensure volume %s on %s: %w", volume.ManifestID, engineIDs[0], err)
			}
			volume.EngineName = name
			volume.EngineID = engineIDs[0]
			volume.HostPath = ""
			if len(volume.Attachments) == 0 {
				volume.Status = PocketVolumeReady
			}
		case "external":
			volume.Status = PocketVolumeFailed
			volume.LastError = "external XSI provider " + volume.Provider + " requires a provider binding adapter"
			_, _ = c.store.SetPocketVolumes(record.ID, volumeRecords)
			return fmt.Errorf("prepare external volume %s: %s", volume.ManifestID, volume.LastError)
		default:
			volume.Status = PocketVolumeFailed
			volume.LastError = "unsupported XSI driver " + volume.Driver
			_, _ = c.store.SetPocketVolumes(record.ID, volumeRecords)
			return fmt.Errorf("prepare volume %s: %s", volume.ManifestID, volume.LastError)
		}
		volume.UpdatedAt = time.Now().UTC()
		c.auditApplicationVolume("APPLICATION_VOLUME_PREPARED", *volume, nil)
	}
	if len(volumeRecords) > 0 {
		if _, err := c.store.SetPocketVolumes(record.ID, volumeRecords); err != nil {
			return fmt.Errorf("persist application volumes: %w", err)
		}
	}

	plans := map[string]PlannedItem{}
	for _, planned := range record.Plan.Items {
		plans[planned.ItemID] = planned
	}
	ensured := map[string]bool{}
	for _, serviceID := range sortedItemIDs(record.Spec.Items) {
		service := record.Spec.Items[serviceID]
		planned, ok := plans[serviceID]
		if !ok {
			continue
		}
		engine, ok := c.engines.Get(planned.EngineID)
		if !ok {
			return fmt.Errorf("engine adapter %s is unavailable", planned.EngineID)
		}
		for _, volume := range service.Volumes {
			if volume.Type == "xallet" {
				path := c.xalletVolumePath(record.ID, volume.Source)
				if err := c.localXSI.EnsureVolume(ctx, path, map[string]string{"co.xallet.application": record.ID}); err != nil {
					return fmt.Errorf("prepare Xallet volume %s: %w", volume.Source, err)
				}
				continue
			}
			if volume.Type == "bind" {
				continue
			}
			manager, ok := engine.(XSI)
			if !ok {
				return fmt.Errorf("engine %s does not support managed volumes", planned.EngineID)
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

func (c *PocketController) cleanupVolumes(ctx context.Context, record PocketRuntimeRecord) []string {
	plans := map[string]PlannedItem{}
	for _, planned := range record.Plan.Items {
		plans[planned.ItemID] = planned
	}
	failures := []string{}
	volumeRecords := append([]PocketVolumeRecord(nil), record.Volumes...)
	for index := range volumeRecords {
		volume := &volumeRecords[index]
		deleteFailures := []string{}
		if volume.Lifecycle == "application" {
			switch volume.Driver {
			case "xallet-local":
				if err := c.localXSI.RemoveVolume(ctx, c.pocketVolumePath(volume.ID)); err != nil {
					failures = append(failures, fmt.Sprintf("remove Xallet volume %s: %v", volume.ManifestID, err))
					deleteFailures = append(deleteFailures, err.Error())
				}
			case "engine-local":
				engineIDs := plannedVolumeEngineIDs(record.Plan, volume.ManifestID)
				if volume.EngineID != "" {
					engineIDs = []EngineID{volume.EngineID}
				}
				for _, engineID := range engineIDs {
					engine, ok := c.engines.Get(engineID)
					if !ok {
						failures = append(failures, fmt.Sprintf("remove volume %s: engine %s unavailable", volume.ManifestID, engineID))
						deleteFailures = append(deleteFailures, "engine "+string(engineID)+" unavailable")
						continue
					}
					manager, ok := engine.(XSI)
					if !ok {
						failures = append(failures, fmt.Sprintf("remove volume %s: engine %s does not support managed volumes", volume.ManifestID, engineID))
						deleteFailures = append(deleteFailures, "engine "+string(engineID)+" does not support managed volumes")
						continue
					}
					if err := manager.RemoveVolume(ctx, managedApplicationVolumeName(volume.ID)); err != nil {
						failures = append(failures, fmt.Sprintf("remove volume %s on %s: %v", volume.ManifestID, engineID, err))
						deleteFailures = append(deleteFailures, err.Error())
					}
				}
			}
			if len(deleteFailures) == 0 {
				if err := c.removeVolumeSnapshots(*volume); err != nil {
					failures = append(failures, fmt.Sprintf("remove snapshots for volume %s: %v", volume.ManifestID, err))
					deleteFailures = append(deleteFailures, err.Error())
				}
			}
			if len(deleteFailures) == 0 {
				volume.Status = PocketVolumeReleased
				volume.HostPath = ""
				volume.EngineID = ""
				volume.EngineName = ""
				volume.LastError = ""
			} else {
				volume.Status = PocketVolumeFailed
				volume.LastError = strings.Join(deleteFailures, "; ")
			}
		} else {
			volume.Status = PocketVolumeReady
			volume.LastError = ""
		}
		volume.Attachments = []PocketVolumeAttachment{}
		volume.UpdatedAt = time.Now().UTC()
		event := "APPLICATION_VOLUME_RELEASED"
		if len(deleteFailures) > 0 {
			event = "APPLICATION_VOLUME_RELEASE_FAILED"
		}
		c.auditApplicationVolume(event, *volume, map[string]any{"deleted": volume.Lifecycle == "application" && len(deleteFailures) == 0})
	}
	if len(volumeRecords) > 0 {
		if _, err := c.store.SetPocketVolumes(record.ID, volumeRecords); err != nil {
			failures = append(failures, "persist released application volumes: "+err.Error())
		}
	}
	removed := map[string]bool{}
	for _, serviceID := range sortedItemIDs(record.Spec.Items) {
		service := record.Spec.Items[serviceID]
		planned, ok := plans[serviceID]
		if !ok {
			continue
		}
		engine, ok := c.engines.Get(planned.EngineID)
		if !ok {
			failures = append(failures, fmt.Sprintf("remove volumes: engine %s unavailable", planned.EngineID))
			continue
		}
		manager, ok := engine.(XSI)
		if !ok {
			continue
		}
		for _, volume := range service.Volumes {
			if volume.Type == "xallet" && volume.Lifecycle == "application" {
				path := c.xalletVolumePath(record.ID, volume.Source)
				if err := c.localXSI.RemoveVolume(ctx, path); err != nil {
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

func plannedVolumeEngineIDs(plan PocketPlan, manifestID string) []EngineID {
	seen := map[EngineID]bool{}
	for _, volume := range plan.Volumes {
		if volume.ID != manifestID {
			continue
		}
		for _, mount := range volume.Mounts {
			seen[mount.EngineID] = true
		}
	}
	ids := make([]EngineID, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (c *PocketController) attachApplicationVolumes(
	applicationID string,
	serviceID string,
	instance Load,
	mounts []PocketVolumeMount,
) error {
	if len(mounts) == 0 {
		return nil
	}
	record, err := c.store.GetPocketRuntime(applicationID)
	if err != nil {
		return err
	}
	changed := false
	for index := range record.Volumes {
		volume := &record.Volumes[index]
		for _, mount := range mounts {
			if mount.Volume != volume.ManifestID {
				continue
			}
			if err := validatePocketVolumeAttachment(*volume, instance.ID, mount.ReadOnly); err != nil {
				return err
			}
			attachments := volume.Attachments[:0]
			for _, attachment := range volume.Attachments {
				if attachment.InstanceID != instance.ID || attachment.Target != mount.Target {
					attachments = append(attachments, attachment)
				}
			}
			volume.Attachments = append(attachments, PocketVolumeAttachment{
				PocketID: instance.PocketID, InstanceID: instance.ID, ServiceID: serviceID, EngineID: instance.EngineID,
				Target: mount.Target, ReadOnly: mount.ReadOnly, AttachedAt: time.Now().UTC(),
			})
			volume.Status = PocketVolumeAttached
			volume.UpdatedAt = time.Now().UTC()
			volume.LastError = ""
			changed = true
			c.auditApplicationVolume("APPLICATION_VOLUME_ATTACHED", *volume, map[string]any{
				"pocketId": instance.PocketID, "instanceId": instance.ID, "serviceId": serviceID, "engineId": instance.EngineID,
				"target": mount.Target, "readOnly": mount.ReadOnly,
			})
		}
	}
	if !changed {
		return nil
	}
	_, err = c.store.SetPocketVolumes(applicationID, record.Volumes)
	return err
}

func (c *PocketController) detachApplicationVolumes(applicationID string, loads []Load) error {
	if len(loads) == 0 {
		return nil
	}
	instanceIDs := make(map[string]bool, len(loads))
	for _, instance := range loads {
		instanceIDs[instance.ID] = true
	}
	record, err := c.store.GetPocketRuntime(applicationID)
	if err != nil {
		return err
	}
	changed := false
	for index := range record.Volumes {
		volume := &record.Volumes[index]
		kept := volume.Attachments[:0]
		for _, attachment := range volume.Attachments {
			if instanceIDs[attachment.InstanceID] {
				changed = true
				c.auditApplicationVolume("APPLICATION_VOLUME_DETACHED", *volume, map[string]any{
					"instanceId": attachment.InstanceID, "serviceId": attachment.ServiceID,
					"engineId": attachment.EngineID, "target": attachment.Target,
				})
				continue
			}
			kept = append(kept, attachment)
		}
		volume.Attachments = kept
		if len(kept) == 0 && volume.Status == PocketVolumeAttached {
			volume.Status = PocketVolumeReady
		}
		volume.UpdatedAt = time.Now().UTC()
	}
	if !changed {
		return nil
	}
	_, err = c.store.SetPocketVolumes(applicationID, record.Volumes)
	return err
}

func (c *PocketController) auditApplicationVolume(kind string, volume PocketVolumeRecord, details map[string]any) {
	control := c.store.ControlPlane()
	if control == nil {
		return
	}
	entity, err := control.GetEntity()
	if err != nil {
		return
	}
	if details == nil {
		details = map[string]any{}
	}
	details["applicationId"] = volume.ApplicationID
	details["manifestId"] = volume.ManifestID
	details["driver"] = volume.Driver
	details["scope"] = volume.Scope
	details["access"] = volume.Access
	details["lifecycle"] = volume.Lifecycle
	if volume.EngineID != "" {
		details["engineId"] = volume.EngineID
	}
	control.audit(entity.ID, kind, volume.ID, details)
}

func (c *PocketController) VolumeViews(applicationID string) ([]PocketVolumeView, error) {
	volumes := c.store.ListPocketVolumes()
	views := make([]PocketVolumeView, 0, len(volumes))
	for _, volume := range volumes {
		if applicationID != "" && volume.ApplicationID != applicationID {
			continue
		}
		usage, available, err := c.pocketVolumeUsage(volume)
		if err != nil {
			return nil, err
		}
		views = append(views, PocketVolumeView{
			PocketVolumeRecord: volume, UsageBytes: usage, UsageAvailable: available,
		})
	}
	return views, nil
}

func (c *PocketController) VolumeView(id string) (PocketVolumeView, error) {
	volume, err := c.store.GetPocketVolume(id)
	if err != nil {
		return PocketVolumeView{}, err
	}
	usage, available, err := c.pocketVolumeUsage(volume)
	if err != nil {
		return PocketVolumeView{}, err
	}
	return PocketVolumeView{
		PocketVolumeRecord: volume, UsageBytes: usage, UsageAvailable: available,
	}, nil
}

func (c *PocketController) DeleteVolume(ctx context.Context, id string) (PocketVolumeView, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	volume, err := c.store.GetPocketVolume(id)
	if err != nil {
		return PocketVolumeView{}, err
	}
	application, err := c.store.GetPocketRuntime(volume.ApplicationID)
	if err != nil {
		return PocketVolumeView{}, err
	}
	if len(volume.Attachments) > 0 || len(application.Loads) > 0 || application.Status == PocketStarting ||
		application.Status == PocketRunning || application.Status == PocketStopping {
		return PocketVolumeView{}, fmt.Errorf("%w: stop application %s before deleting volume %s", ErrPocketVolumeInUse, application.ID, id)
	}
	switch volume.Driver {
	case "xallet-local":
		if err := c.localXSI.RemoveVolume(ctx, c.pocketVolumePath(volume.ID)); err != nil {
			return PocketVolumeView{}, fmt.Errorf("delete volume %s: %w", id, err)
		}
	case "engine-local":
		if volume.EngineID != "" {
			engine, ok := c.engines.Get(volume.EngineID)
			if !ok {
				return PocketVolumeView{}, fmt.Errorf("delete volume %s: engine %s is unavailable", id, volume.EngineID)
			}
			manager, ok := engine.(XSI)
			if !ok {
				return PocketVolumeView{}, fmt.Errorf("delete volume %s: engine %s does not support managed volumes", id, volume.EngineID)
			}
			if err := manager.RemoveVolume(ctx, managedApplicationVolumeName(volume.ID)); err != nil {
				return PocketVolumeView{}, fmt.Errorf("delete volume %s: %w", id, err)
			}
		}
	}
	if err := c.removeVolumeSnapshots(volume); err != nil {
		return PocketVolumeView{}, err
	}
	for index := range application.Volumes {
		if application.Volumes[index].ID != id {
			continue
		}
		application.Volumes[index].Status = PocketVolumeReleased
		application.Volumes[index].HostPath = ""
		application.Volumes[index].EngineID = ""
		application.Volumes[index].EngineName = ""
		application.Volumes[index].Attachments = []PocketVolumeAttachment{}
		application.Volumes[index].Snapshots = []PocketVolumeSnapshot{}
		application.Volumes[index].LastError = ""
		application.Volumes[index].UpdatedAt = time.Now().UTC()
		volume = application.Volumes[index]
		break
	}
	if _, err := c.store.SetPocketVolumes(application.ID, application.Volumes); err != nil {
		return PocketVolumeView{}, err
	}
	c.auditApplicationVolume("APPLICATION_VOLUME_DELETED", volume, nil)
	return PocketVolumeView{PocketVolumeRecord: volume, UsageAvailable: volume.Driver == "xallet-local"}, nil
}

func (c *PocketController) pocketVolumeUsage(volume PocketVolumeRecord) (int64, bool, error) {
	if volume.Driver != "xallet-local" {
		return 0, false, nil
	}
	path := volume.HostPath
	if path == "" {
		path = c.pocketVolumePath(volume.ID)
	}
	var total int64
	err := filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	if os.IsNotExist(err) {
		return 0, true, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("measure volume %s: %w", volume.ID, err)
	}
	return total, true, nil
}

func (c *PocketController) resolveEnvironment(service PocketItem) (map[string]string, error) {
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

func (c *PocketController) resolveSecrets(service PocketItem) (map[string]string, error) {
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
