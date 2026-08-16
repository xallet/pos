package runtime

import (
	"context"
	"errors"
	"fmt"
	"reflect"
)

// pocketCompositionSpec compiles the public Pocket container-composition
// fields to the managed OCI controller's internal planning contract. The
// controller is an implementation detail; the public resource remains one
// Pocket containing container Items.
func pocketCompositionSpec(pocket PocketRecord) (PocketSpec, bool, error) {
	if pocket.Composition == nil {
		return PocketSpec{}, false, nil
	}
	if len(pocket.Items) == 0 {
		return PocketSpec{}, true, errors.New("a Pocket composition requires at least one container item")
	}
	spec := PocketSpec{Name: pocket.PocketID, Networks: cloneNetworkSpecs(pocket.Composition.Networks), Volumes: clonePocketVolumeSpecs(pocket.Composition.Volumes), Items: make(map[string]PocketItem, len(pocket.Items))}
	spec.Extension.Mode = pocket.Composition.Mode
	spec.Extension.Domain = pocket.Composition.Domain
	spec.Extension.Placement.Strategy = pocket.Composition.Placement.Strategy
	for _, item := range pocket.Items {
		if item.Kind != PocketItemContainer {
			return PocketSpec{}, true, fmt.Errorf("Pocket composition item %s must be a container", item.ID)
		}
		if item.Image == "" {
			return PocketSpec{}, true, fmt.Errorf("Pocket composition container %s requires image", item.ID)
		}
		spec.Items[item.ID] = cloneCompositionItem(item)
	}
	return spec, true, nil
}

func cloneCompositionItem(item PocketItem) PocketItem {
	item.LoadIDs = nil
	item.Configuration = clonePocketConfiguration(item.Configuration)
	item.Plugin = clonePluginReference(item.Plugin)
	item.Build = cloneImageBuildSpec(item.Build)
	item.Command = append([]string(nil), item.Command...)
	item.Environment = cloneStringMap(item.Environment)
	item.Secrets = cloneSecretReferences(item.Secrets)
	item.Volumes = append([]VolumeSpec(nil), item.Volumes...)
	item.Mounts = append([]PocketVolumeMount(nil), item.Mounts...)
	item.Networks = append([]string(nil), item.Networks...)
	item.Devices = append([]DeviceSpec(nil), item.Devices...)
	item.Health = cloneContainerHealthSpec(item.Health)
	item.Startup = cloneStartupPolicy(item.Startup)
	item.DependsOn = cloneDependencies(item.DependsOn)
	item.CapAdd = append([]string(nil), item.CapAdd...)
	item.SecurityOpt = append([]string(nil), item.SecurityOpt...)
	item.RunArgs = append([]string(nil), item.RunArgs...)
	item.PreStartCommands = append([]string(nil), item.PreStartCommands...)
	item.PostStartCommands = append([]string(nil), item.PostStartCommands...)
	item.Extension.Engine = cloneEnginePlacement(item.Extension.Engine)
	item.Extension.Endpoints = cloneEndpointSpecs(item.Extension.Endpoints)
	return item
}

func cloneNetworkSpecs(values map[string]NetworkSpec) map[string]NetworkSpec {
	cloned := make(map[string]NetworkSpec, len(values))
	for id, value := range values {
		cloned[id] = value
	}
	return cloned
}

func clonePocketVolumeSpecs(values map[string]PocketVolumeSpec) map[string]PocketVolumeSpec {
	cloned := make(map[string]PocketVolumeSpec, len(values))
	for id, value := range values {
		cloned[id] = value
	}
	return cloned
}

// BindCompositionPocket associates controller-owned container instances with
// the original user Pocket and removes transient engine-group records from the
// public Pocket inventory.
func (s *Store) BindCompositionPocket(pocketID, applicationID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pocket, ok := s.pockets[pocketID]
	if !ok {
		return ErrPocketNotFound
	}
	record, ok := s.pocketRuntimes[applicationID]
	if !ok {
		return ErrPocketNotFound
	}
	pocket.ApplicationID = applicationID
	planned := make(map[string]PlannedItem, len(record.Plan.Items))
	for _, value := range record.Plan.Items {
		planned[value.ItemID] = value
	}
	loadIDs := make([]string, 0, len(record.Plan.Items))
	for index := range pocket.Items {
		item := &pocket.Items[index]
		value, found := planned[item.ID]
		if !found {
			continue
		}
		replicas := value.Replicas
		if replicas <= 0 {
			replicas = effectiveReplicas(*item)
		}
		item.LoadIDs = make([]string, 0, replicas)
		for replica := 1; replica <= replicas; replica++ {
			loadID := pocketLoadID(applicationID, item.ID, replica)
			item.LoadIDs = append(item.LoadIDs, loadID)
			loadIDs = append(loadIDs, loadID)
			if state, exists := s.states[loadID]; exists {
				state.DesiredStatus = itemDesiredStatus(*item)
				state.Message = "materialized from Pocket container composition"
				s.states[loadID] = state
			}
		}
	}
	pocket.LoadIDs = uniquePocketStrings(loadIDs)
	s.pockets[pocketID] = pocket
	for _, group := range record.Plan.Pockets {
		if group.PocketID != pocketID {
			delete(s.pockets, group.PocketID)
		}
	}
	return s.persistLocked()
}

func (s *Supervisor) reconcilePocketComposition(ctx context.Context, pocket PocketRecord) error {
	spec, composed, err := pocketCompositionSpec(pocket)
	if err != nil || !composed {
		return err
	}
	if current, getErr := s.store.GetPocketRuntime(spec.Name); getErr == nil && reflect.DeepEqual(current.Spec, spec) {
		return s.store.BindCompositionPocket(pocket.PocketID, spec.Name)
	}
	inventories := s.engines.List()
	if len(inventories) == 0 {
		inventories = s.engines.ProbeAll(ctx)
	}
	plan, err := s.planner.Plan(spec, inventories)
	if err != nil {
		return fmt.Errorf("plan Pocket container composition: %w", err)
	}
	if _, err := s.store.SavePocket(spec, plan); err != nil {
		return fmt.Errorf("save Pocket container composition: %w", err)
	}
	return s.store.BindCompositionPocket(pocket.PocketID, spec.Name)
}
