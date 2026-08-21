package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"time"
)

const defaultComputerOCIResourceObservationTimeout = 15 * time.Second

// computerOCIResourceObservationContext makes background monitor invocations
// bounded without overriding an explicit caller deadline.  The latter lets an
// operator deliberately allow a longer scan while normal reconciliation and
// HTTP-triggered observations remain responsive.
func computerOCIResourceObservationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, defaultComputerOCIResourceObservationTimeout)
}

type containerStatsReader interface {
	Stats(context.Context, EngineInstance) (map[string]string, error)
}

// ObserveLocalOCIResources adds privacy-safe observations for every Container,
// Network, and Volume an available OCI engine exposes. Engine-native resource
// IDs never enter Computer inventory: they are transformed into stable local
// observation IDs. Explicitly Xallet-owned resources are managed; all others
// are observed read-only. Only Container metrics contribute to placement
// pressure; no external resource becomes lifecycle-controllable.
func (c *ControlPlane) ObserveLocalOCIResources(ctx context.Context, engines *ContainerEngineRegistry) (HostRuntimeInventory, error) {
	ctx, cancel := computerOCIResourceObservationContext(ctx)
	defer cancel()

	identity, err := c.store.LocalIdentity()
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	if engines == nil {
		return inventory, nil
	}
	previousHealth := inventory.Computer.Health

	now := c.now()
	containers := make([]HostRuntimeContainer, 0, len(inventory.Containers))
	objects := make([]HostRuntimeObject, 0, len(inventory.Objects))
	workers := make([]HostRuntimeWorker, 0, len(inventory.Workers))
	packages := append([]HostRuntimePackage(nil), inventory.Packages...)
	relations := append([]HostRuntimeRelation(nil), inventory.Relations...)
	containerObservationComplete := true
	availableEngineCount := 0
	engineObservations := []ComputerContainerEngineObservation{}
	knownManagedIDs := knownManagedContainerIDs(c.store)
	for _, engineInventory := range inventory.Engines {
		if ctx.Err() != nil {
			containerObservationComplete = false
			break
		}
		if !engineInventory.Available {
			continue
		}
		availableEngineCount++
		engineObservation := ComputerContainerEngineObservation{EngineID: engineInventory.EngineID, ContainerStatus: "complete", ObservedAt: now}
		engine, found := engines.Get(engineInventory.EngineID)
		if !found {
			containerObservationComplete = false
			engineObservation.ContainerStatus = "unavailable"
			engineObservations = append(engineObservations, engineObservation)
			continue
		}
		managedIDs := map[string]bool{}
		if lister, supported := engine.(ContainerResourceLister); supported {
			if containerIDs, listErr := lister.ListContainers(ctx); listErr == nil {
				for _, nativeID := range containerIDs {
					managedIDs[nativeID] = true
				}
			}
		}
		observedIDs := make([]string, 0, len(managedIDs))
		observedAll := false
		if observer, supported := engine.(ContainerObserver); supported {
			if containerIDs, listErr := observer.ListObservedContainers(ctx); listErr == nil {
				observedIDs = append(observedIDs, containerIDs...)
				observedAll = true
			} else if ctx.Err() != nil {
				engineObservation.ContainerStatus = "timed-out"
			} else {
				engineObservation.ContainerStatus = "unavailable"
			}
		} else {
			engineObservation.ContainerStatus = "unsupported"
		}
		if !observedAll {
			containerObservationComplete = false
		}
		if len(observedIDs) == 0 {
			for nativeID := range managedIDs {
				observedIDs = append(observedIDs, nativeID)
			}
		}
		for _, nativeID := range uniqueSortedStrings(observedIDs) {
			if ctx.Err() != nil {
				containerObservationComplete = false
				engineObservation.ContainerStatus = "timed-out"
				break
			}
			if nativeID == "" {
				continue
			}
			state, inspectErr := engine.Inspect(ctx, EngineInstance{ID: nativeID, EngineID: engine.ID()})
			if ctx.Err() != nil {
				containerObservationComplete = false
				engineObservation.ContainerStatus = "timed-out"
				break
			}
			if inspectErr != nil || !state.Exists {
				containerObservationComplete = false
				if engineObservation.ContainerStatus == "complete" {
					engineObservation.ContainerStatus = "partial"
				}
				continue
			}
			cpuPercent, memoryBytes, cpuObserved, memoryObserved := containerResourceUsage(ctx, engine, nativeID, state.Running)
			if ctx.Err() != nil {
				containerObservationComplete = false
				engineObservation.ContainerStatus = "timed-out"
				break
			}
			managed := managedIDs[nativeID] || knownManagedIDs[engine.ID()][nativeID]
			objectID, source, ownership := observedContainerObservationID(engine.ID(), nativeID), "oci-runtime", "observed"
			if managed {
				objectID, source, ownership = managedContainerObservationID(engine.ID(), nativeID), "xallet-runtime", "managed"
			}
			managerID := ociPackageID(engine.ID())
			containers = append(containers, HostRuntimeContainer{
				Schema:         "xallet.runtime.container.v1",
				ID:             objectID,
				ManagerID:      managerID,
				RuntimeID:      engine.ID(),
				Status:         state.Status,
				Health:         state.Health,
				Ownership:      ownership,
				CPUPercent:     cpuPercent,
				MemoryBytes:    memoryBytes,
				CPUObserved:    cpuObserved,
				MemoryObserved: memoryObserved,
				ObservedAt:     now,
			})
			relations = append(relations, HostRuntimeRelation{Schema: "xallet.runtime.relation.v1", From: managerID, To: objectID, Kind: "creates", Evidence: []string{source}, Confidence: "high", ObservedAt: now})
			if state.Running {
				workerPackageID := containerWorkerPackageID(objectID)
				packages = append(packages, HostRuntimePackage{Schema: "xallet.runtime.package.v1", ID: workerPackageID, Name: "Container Worker", Roles: []PackageRole{PackageRoleWorker}, SourceKind: "image", InstalledBy: managerID, RuntimeID: engine.ID(), Ownership: ownership, Status: "available", ObservedAt: now})
				workerID := "worker:" + strings.TrimPrefix(objectID, "container:")
				workers = append(workers, HostRuntimeWorker{Schema: "xallet.runtime.worker.v1", ID: workerID, PackageID: workerPackageID, ContainerID: objectID, ManagerID: managerID, Status: state.Status, Health: state.Health, Ownership: ownership, CPUPercent: cpuPercent, MemoryBytes: memoryBytes, CPUObserved: cpuObserved, MemoryObserved: memoryObserved, ObservedAt: now})
				relations = append(relations, HostRuntimeRelation{Schema: "xallet.runtime.relation.v1", From: objectID, To: workerID, Kind: "contains", Evidence: []string{"container.inspect"}, Confidence: "high", ObservedAt: now})
			}
		}
		networkStatus := observeOCIResourceStatus(ctx, engine, "network")
		volumeStatus := observeOCIResourceStatus(ctx, engine, "volume")
		if networkObjects, _ := observeOCIResourceObjects(ctx, engine, HostRuntimeKindNetwork, now); networkObjects != nil {
			objects = append(objects, networkObjects...)
		}
		if volumeObjects, _ := observeOCIResourceObjects(ctx, engine, HostRuntimeKindVolume, now); volumeObjects != nil {
			objects = append(objects, volumeObjects...)
		}
		engineObservation.NetworkStatus = networkStatus
		engineObservation.VolumeStatus = volumeStatus
		engineObservations = append(engineObservations, engineObservation)
	}
	if ctx.Err() != nil {
		// The deadline may expire before the loop reaches its first engine.
		// Still name every affected available runtime with a safe status, so the
		// operator can act on the gap instead of seeing only a global incomplete
		// scan. Do not include a raw deadline or engine error string here.
		recorded := map[EngineID]bool{}
		for _, observation := range engineObservations {
			recorded[observation.EngineID] = true
		}
		for _, engineInventory := range inventory.Engines {
			if engineInventory.Available && !recorded[engineInventory.EngineID] {
				engineObservations = append(engineObservations, ComputerContainerEngineObservation{
					EngineID: engineInventory.EngineID, ContainerStatus: "timed-out", NetworkStatus: "timed-out", VolumeStatus: "timed-out", ObservedAt: now,
				})
			}
		}
	}
	if availableEngineCount == 0 {
		containerObservationComplete = false
	}
	sort.Slice(containers, func(i, j int) bool { return containers[i].ID < containers[j].ID })
	sort.Slice(workers, func(i, j int) bool { return workers[i].ID < workers[j].ID })
	inventory.Containers = containers
	inventory.Workers = workers
	for _, container := range containers {
		source := "oci-runtime"
		if container.Ownership == "managed" {
			source = "xallet-runtime"
		}
		objects = append(objects, HostRuntimeObject{Schema: "xallet.runtime.object.v1", ID: container.ID, Kind: HostRuntimeKindContainer, PackageID: container.ManagerID, ManagerID: container.ManagerID, RuntimeID: container.RuntimeID, Status: container.Status, Health: container.Health, Source: source, Ownership: container.Ownership, CPUPercent: container.CPUPercent, MemoryBytes: container.MemoryBytes, CPUObserved: container.CPUObserved, MemoryObserved: container.MemoryObserved, ObservedAt: container.ObservedAt})
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].ID < objects[j].ID })
	inventory.Objects = objects
	inventory.Packages = mergeRuntimePackages(packages)
	inventory.Relations = mergeRuntimeRelations(relations)
	sort.Slice(engineObservations, func(i, j int) bool { return engineObservations[i].EngineID < engineObservations[j].EngineID })
	networkObservationComplete := availableEngineCount > 0
	volumeObservationComplete := availableEngineCount > 0
	for _, observation := range engineObservations {
		if observation.NetworkStatus != "complete" {
			networkObservationComplete = false
		}
		if observation.VolumeStatus != "complete" {
			volumeObservationComplete = false
		}
	}
	resourceObservationComplete := containerObservationComplete && networkObservationComplete && volumeObservationComplete
	inventory.Computer.OCIResourceObservation = ComputerOCIResourceObservation{
		Complete: resourceObservationComplete, ContainerComplete: containerObservationComplete,
		NetworkComplete: networkObservationComplete, VolumeComplete: volumeObservationComplete,
		Engines: engineObservations, ObservedAt: now,
	}
	// Container telemetry is a useful observation of Xallet-owned Loads, but
	// it is not a full Computer probe. In particular it says nothing about
	// current Packages, display state, or engines that expose no container-list
	// capability. Keep the inventory freshness clock owned by
	// PublishLocalRuntimeInventory; each Container carries its own ObservedAt.
	c.syncComputerInventory(&inventory)
	if err := c.applyHostRuntimeInventory(inventory); err != nil {
		return HostRuntimeInventory{}, err
	}
	entity, entityErr := c.GetEntity()
	if entityErr == nil {
		c.audit(entity.ID, "HOST_RUNTIME_OCI_RESOURCES_OBSERVED", inventory.NodeID, map[string]any{
			"managedContainerCount":  inventory.Computer.Health.ManagedContainerCount,
			"externalContainerCount": inventory.Computer.Health.ExternalContainerCount,
			"managedNetworkCount":    inventory.Computer.Health.ManagedNetworkCount,
			"externalNetworkCount":   inventory.Computer.Health.ExternalNetworkCount,
			"managedVolumeCount":     inventory.Computer.Health.ManagedVolumeCount,
			"externalVolumeCount":    inventory.Computer.Health.ExternalVolumeCount,
		})
		c.recordComputerHealthTransition(entity.ID, inventory.NodeID, previousHealth, inventory.Computer.Health)
		c.control("HOST_RUNTIME_INVENTORY_UPDATED", entity.ID, map[string]any{"nodeId": inventory.NodeID})
	}
	return cloneHostRuntimeInventory(inventory), nil
}

func observeOCIResourceObjects(ctx context.Context, engine ContainerEngine, kind string, observedAt time.Time) ([]HostRuntimeObject, string) {
	var managedIDs, observedIDs []string
	if lister, ok := engine.(ContainerResourceLister); ok {
		if kind == HostRuntimeKindNetwork {
			managedIDs, _ = lister.ListNetworks(ctx)
		} else {
			managedIDs, _ = lister.ListVolumes(ctx)
		}
	}
	managed := map[string]bool{}
	for _, id := range managedIDs {
		managed[id] = true
	}
	status := "unsupported"
	if kind == HostRuntimeKindNetwork {
		if observer, ok := engine.(ContainerNetworkObserver); ok {
			observedIDs, _ = observer.ListObservedNetworks(ctx)
			status = "complete"
		}
	} else if observer, ok := engine.(ContainerVolumeObserver); ok {
		observedIDs, _ = observer.ListObservedVolumes(ctx)
		status = "complete"
	}
	if len(observedIDs) == 0 {
		observedIDs = managedIDs
	}
	result := make([]HostRuntimeObject, 0, len(observedIDs))
	for _, nativeID := range uniqueSortedStrings(observedIDs) {
		if strings.TrimSpace(nativeID) == "" {
			continue
		}
		digest := sha256.Sum256([]byte("observed\x00" + string(engine.ID()) + "\x00" + kind + "\x00" + nativeID))
		ownership, source := "observed", "oci-runtime"
		if managed[nativeID] {
			ownership, source = "managed", "xallet-runtime"
		}
		result = append(result, HostRuntimeObject{Schema: "xallet.runtime.object.v1", ID: kind + ":" + string(engine.ID()) + "/" + hex.EncodeToString(digest[:12]), Kind: kind, RuntimeID: engine.ID(), Source: source, Ownership: ownership, Status: "observed", ObservedAt: observedAt})
	}
	return result, status
}

// knownManagedContainerIDs is a local control-plane truth source for the
// managed/observed boundary. It complements, but never replaces, the engine's
// label query: when that query has a transient failure, a persisted Xallet
// Pocket Load must not be relabelled as an external container merely because
// the engine could still list it globally.
func knownManagedContainerIDs(store *Store) map[EngineID]map[string]bool {
	result := map[EngineID]map[string]bool{}
	if store == nil {
		return result
	}
	for _, record := range store.ListPocketRuntimes() {
		for _, load := range record.Loads {
			if load.EngineID == "" || load.EngineNativeID == "" {
				continue
			}
			if result[load.EngineID] == nil {
				result[load.EngineID] = map[string]bool{}
			}
			result[load.EngineID][load.EngineNativeID] = true
		}
	}
	return result
}

// observeOCIResourceStatus reports whether an OCI manager completed a
// privacy-safe resource scan. Networks and volumes are environment resources,
// not Packages, Containers, or Workers, so their individual records do not
// belong in the software graph.
func observeOCIResourceStatus(ctx context.Context, engine ContainerEngine, kind string) string {
	lister, listerOK := engine.(ContainerResourceLister)
	if listerOK {
		var err error
		if kind == HostRuntimeKindNetwork {
			_, err = lister.ListNetworks(ctx)
		} else {
			_, err = lister.ListVolumes(ctx)
		}
		if err != nil && ctx.Err() != nil {
			return "timed-out"
		}
	}
	status := "unsupported"
	if kind == "network" {
		if observer, ok := engine.(ContainerNetworkObserver); ok {
			if _, err := observer.ListObservedNetworks(ctx); err == nil {
				status = "complete"
			} else if ctx.Err() != nil {
				status = "timed-out"
			} else {
				status = "unavailable"
			}
		}
	} else if observer, ok := engine.(ContainerVolumeObserver); ok {
		if _, err := observer.ListObservedVolumes(ctx); err == nil {
			status = "complete"
		} else if ctx.Err() != nil {
			status = "timed-out"
		} else {
			status = "unavailable"
		}
	}
	return status
}

// containerResourceUsage reads the small, operationally useful subset of
// engine stats for any observed running container. Statistics are best-effort:
// an unavailable CPU or memory sample remains unknown rather than becoming
// zero resource pressure.
func containerResourceUsage(ctx context.Context, engine ContainerEngine, nativeID string, running bool) (cpuPercent float64, memoryBytes uint64, cpuObserved bool, memoryObserved bool) {
	if !running {
		return 0, 0, false, false
	}
	reader, ok := engine.(containerStatsReader)
	if !ok {
		return 0, 0, false, false
	}
	stats, err := reader.Stats(ctx, EngineInstance{ID: nativeID, EngineID: engine.ID()})
	if err != nil {
		return 0, 0, false, false
	}
	cpuPercent, cpuObserved = containerCPUPercentObserved(stats)
	memoryBytes, memoryObserved = containerMemoryBytesObserved(stats)
	return cpuPercent, memoryBytes, cpuObserved, memoryObserved
}

func containerCPUPercent(stats map[string]string) float64 {
	value, _ := containerCPUPercentObserved(stats)
	return value
}

func containerCPUPercentObserved(stats map[string]string) (float64, bool) {
	for _, key := range []string{"CPUPerc", "CPU %", "cpu"} {
		value := strings.TrimSpace(strings.TrimSuffix(stats[key], "%"))
		if value == "" {
			continue
		}
		if parsed, err := strconv.ParseFloat(value, 64); err == nil && parsed >= 0 {
			return parsed, true
		}
	}
	return 0, false
}

func containerMemoryBytes(stats map[string]string) uint64 {
	value, _ := containerMemoryBytesObserved(stats)
	return value
}

func containerMemoryBytesObserved(stats map[string]string) (uint64, bool) {
	for _, key := range []string{"MemUsage", "Mem Usage", "memory"} {
		value := strings.TrimSpace(strings.Split(stats[key], "/")[0])
		if parsed, ok := parseContainerMemoryBytes(value); ok {
			return parsed, true
		}
	}
	return 0, false
}

func parseContainerMemoryBytes(value string) (uint64, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	index := 0
	for index < len(value) && ((value[index] >= '0' && value[index] <= '9') || value[index] == '.') {
		index++
	}
	if index == 0 {
		return 0, false
	}
	number, err := strconv.ParseFloat(value[:index], 64)
	if err != nil || number < 0 {
		return 0, false
	}
	unit := strings.ToLower(strings.TrimSpace(value[index:]))
	multipliers := map[string]float64{
		"b": 1, "kb": 1000, "mb": 1000 * 1000, "gb": 1000 * 1000 * 1000,
		"kib": 1024, "mib": 1024 * 1024, "gib": 1024 * 1024 * 1024,
	}
	multiplier, ok := multipliers[unit]
	if !ok {
		return 0, false
	}
	return uint64(number * multiplier), true
}

func managedContainerObservationID(runtimeID EngineID, nativeID string) string {
	digest := sha256.Sum256([]byte(string(runtimeID) + "\x00" + nativeID))
	return "container:xallet/" + string(runtimeID) + "/" + hex.EncodeToString(digest[:12])
}

func observedContainerObservationID(runtimeID EngineID, nativeID string) string {
	digest := sha256.Sum256([]byte("observed\x00" + string(runtimeID) + "\x00" + nativeID))
	return "container:observed/" + string(runtimeID) + "/" + hex.EncodeToString(digest[:12])
}

func containerWorkerPackageID(containerID string) string {
	return "package:worker/" + strings.TrimPrefix(containerID, "container:")
}
