package runtime

import (
	"context"
	"fmt"
	"sort"
)

// ReconcileOrphans discovers engine resources labelled
// co.xallet.managed=true that are no longer referenced by any persisted
// application record and removes them. This recovers resources left behind after
// forced exits, partial starts, or lost persisted instance IDs.
//
// The sweep runs under the controller mutex so it cannot race an in-flight
// Start (which persists every created instance before completing). Only
// engines that implement ContainerResourceLister participate; Apple Container
// is skipped.
func (c *ApplicationController) ReconcileOrphans(ctx context.Context) []error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.reconcileOrphansLocked(ctx)
}

func (c *ApplicationController) reconcileOrphansLocked(ctx context.Context) []error {
	knownContainers := map[string]bool{}
	knownNetworks := map[string]bool{}
	knownVolumes := map[string]bool{}
	for _, record := range c.store.ListApplications() {
		for _, instance := range record.Instances {
			knownContainers[instance.EngineNativeID] = true
		}
		names := make([]string, 0, len(record.Spec.Networks))
		for name := range record.Spec.Networks {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			knownNetworks[managedNetworkName(record.ID, name)] = true
		}
		for _, volume := range record.Volumes {
			if volume.EngineName != "" {
				knownVolumes[volume.EngineName] = true
			}
		}
		for serviceID := range record.Spec.Services {
			for _, volume := range record.Spec.Services[serviceID].Volumes {
				if volume.Source != "" {
					knownVolumes[volume.Source] = true
				}
			}
		}
	}

	failures := []error{}
	for _, engine := range c.engines.List() {
		lister, ok := engine.(ContainerResourceLister)
		if !ok {
			continue
		}
		for _, container := range listOrphaned(ctx, lister.ListContainers, knownContainers) {
			if err := removeOrphanContainer(ctx, engine, container); err != nil {
				failures = append(failures, err)
			}
		}
		for _, network := range listOrphaned(ctx, lister.ListNetworks, knownNetworks) {
			if manager, ok := engine.(ContainerNetworkManager); ok {
				if err := manager.RemoveNetwork(ctx, network); err != nil {
					failures = append(failures, fmt.Errorf("remove orphan network %s on %s: %w", network, engine.ID(), err))
				}
			}
		}
		for _, volume := range listOrphaned(ctx, lister.ListVolumes, knownVolumes) {
			if manager, ok := engine.(ContainerVolumeManager); ok {
				if err := manager.RemoveVolume(ctx, volume); err != nil {
					failures = append(failures, fmt.Errorf("remove orphan volume %s on %s: %w", volume, engine.ID(), err))
				}
			}
		}
	}
	return failures
}

func listOrphaned(
	ctx context.Context,
	request func(context.Context) ([]string, error),
	known map[string]bool,
) []string {
	orphans := []string{}
	items, err := request(ctx)
	if err != nil {
		return orphans
	}
	for _, item := range items {
		if !known[item] {
			orphans = append(orphans, item)
		}
	}
	return orphans
}

func removeOrphanContainer(ctx context.Context, engine ContainerEngine, id string) error {
	instance := EngineInstance{ID: id, EngineID: engine.ID()}
	if err := engine.Stop(ctx, instance, 10); err != nil {
		return fmt.Errorf("stop orphan container %s on %s: %v", id, engine.ID(), err)
	}
	if err := engine.Remove(ctx, instance); err != nil {
		return fmt.Errorf("remove orphan container %s on %s: %v", id, engine.ID(), err)
	}
	return nil
}
