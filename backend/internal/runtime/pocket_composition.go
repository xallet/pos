package runtime

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// pocketCompositionSpec compiles the public Pocket container-composition
// fields to the managed OCI controller's internal planning contract. The
// controller is an implementation detail; the public resource remains one
// Pocket containing container Items.
func pocketCompositionSpec(pocket PocketRecord) (PocketSpec, bool, error) {
	if pocketCompositionDistributed(pocket.Composition) {
		// Distributed Pockets intentionally do not become one local OCI
		// application. Their container Items are materialized as independent
		// portable Loads and are activated only by their own local or remote
		// placement command.
		return PocketSpec{}, false, nil
	}
	composition, err := compositionWithPocketCore(pocket.Composition, pocketCoreItems(pocket.Items))
	if err != nil {
		return PocketSpec{}, true, err
	}
	if composition == nil {
		return PocketSpec{}, false, nil
	}
	if len(pocket.Items) == 0 {
		return PocketSpec{}, true, errors.New("a Pocket composition requires at least one container item")
	}
	spec := PocketSpec{Name: pocket.PocketID, Networks: cloneNetworkSpecs(composition.Networks), Volumes: clonePocketVolumeSpecs(composition.Volumes), Items: make(map[string]PocketItem, len(pocket.Items))}
	spec.Extension.Mode = composition.Mode
	spec.Extension.Domain = composition.Domain
	spec.Extension.Rollout = composition.Rollout
	spec.Extension.Placement.Strategy = composition.Placement.Strategy
	for _, item := range pocket.Items {
		if item.Materialization == PocketItemMaterializesState {
			continue
		}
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

func pocketCompositionDistributed(composition *PocketComposition) bool {
	return composition != nil && strings.EqualFold(strings.TrimSpace(composition.Placement.Strategy), "distributed")
}

// compositionWithPocketCore lowers Core Items to the existing managed OCI
// planner only when the Pocket opts into container composition.
func compositionWithPocketCore(composition *PocketComposition, core []PocketCore) (*PocketComposition, error) {
	if composition == nil {
		return nil, nil
	}
	merged := clonePocketComposition(composition)
	if merged.Networks == nil {
		merged.Networks = map[string]NetworkSpec{}
	}
	if merged.Volumes == nil {
		merged.Volumes = map[string]PocketVolumeSpec{}
	}
	for _, value := range core {
		switch value.Kind {
		case PocketCoreNetwork:
			if _, exists := merged.Networks[value.ID]; exists {
				return nil, fmt.Errorf("Pocket Core network %q conflicts with composition network", value.ID)
			}
			merged.Networks[value.ID] = NetworkSpec{Driver: value.Driver, Internal: value.Mode == "private", Scope: coreNetworkScope(value), Labels: map[string]string{"xallet.core": value.ID}}
		case PocketCoreStorage:
			if _, exists := merged.Volumes[value.ID]; exists {
				return nil, fmt.Errorf("Pocket Core storage %q conflicts with composition volume", value.ID)
			}
			merged.Volumes[value.ID] = PocketVolumeSpec{Driver: coreStorageDriver(value), Scope: coreStorageScope(value), Provider: value.Provider, Reference: value.Reference, Transfer: coreStorageTransfer(value), Access: value.Access, Lifecycle: value.Lifecycle}
		}
	}
	return merged, nil
}

func coreNetworkScope(value PocketCore) string {
	if value.Scope != "" {
		return value.Scope
	}
	return "engine-local"
}

func coreStorageDriver(value PocketCore) string {
	if value.Driver != "" {
		return value.Driver
	}
	if value.Class == "engine-local" {
		return "engine-local"
	}
	return "xallet-local"
}

func coreStorageScope(value PocketCore) string {
	if value.Scope != "" {
		return value.Scope
	}
	if value.Class == "engine-local" {
		return "engine"
	}
	return "host"
}

// coreStorageTransfer records an explicit mobility contract. A transferable
// local Core remains local until the XSI snapshot handoff, target import, and
// empty-volume restore complete; the marker must never be treated as live
// replication or automatic placement movement.
func coreStorageTransfer(value PocketCore) string {
	if value.Class == "transferable-local" {
		return "snapshot"
	}
	return ""
}

func cloneCompositionItem(item PocketItem) PocketItem {
	item.LoadIDs = nil
	item.Runtime = nil
	item.Configuration = clonePocketConfiguration(item.Configuration)
	item.Uses = clonePocketItemUses(item.Uses)
	item.Connects = clonePocketItemConnections(item.Connects)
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
	if !s.validatePocketItemServices(pocket) {
		return nil
	}
	if pocketCompositionDistributed(pocket.Composition) {
		return s.resolveDistributedPocketContainerFoundations(ctx, pocket)
	}
	spec, composed, err := pocketCompositionSpec(pocket)
	if err != nil || !composed {
		return err
	}
	for _, item := range pocket.Items {
		if item.Materialization == PocketItemMaterializesState {
			continue
		}
		if ready, message := pocketItemCoreUsesReady(pocket, item); !ready {
			s.blockPocketContainerFoundations(pocket, message)
			return nil
		}
	}
	current, currentErr := s.store.GetPocketRuntime(spec.Name)
	currentExists := currentErr == nil
	plan := current.Plan
	if !currentExists || !reflect.DeepEqual(current.Spec, spec) {
		plan, err = s.planPocket(ctx, spec)
		if err != nil {
			activation := s.ensurePocketContainerRuntimeReady(ctx, pocket, spec)
			if activation.RequiresApproval {
				s.setPocketActivationState(pocket, activation)
				return nil
			}
			if activation.Ready {
				plan, err = s.planPocket(ctx, spec)
			}
			if err != nil && activation.Attempted {
				s.blockPocketContainerFoundations(pocket, formatPackageActivationFailure(activation, err))
				return nil
			}
		}
		if err != nil {
			s.blockPocketContainerFoundations(pocket, "container execution is blocked: "+err.Error())
			return nil
		}
	}
	if !s.resolvePocketContainerFoundations(pocket, plan) {
		// A missing Manager Package or OCI Container capability is an expected, recoverable
		// placement condition. Item runtime state carries the reason and the
		// Load reconciler keeps any affected Load blocked rather than restarting.
		return nil
	}
	if currentExists && reflect.DeepEqual(current.Spec, spec) {
		return s.store.BindCompositionPocket(pocket.PocketID, spec.Name)
	}
	if _, err := s.store.SavePocket(spec, plan); err != nil {
		return fmt.Errorf("save Pocket container composition: %w", err)
	}
	return s.store.BindCompositionPocket(pocket.PocketID, spec.Name)
}

// planPocket composes a Pocket from the locally observed Manager Packages.
// Runtime eligibility is still evaluated from EngineInventory, but the final
// Package/Node choice is made by the kernel-backed PocketPlanner contract.
func (s *Supervisor) planPocket(ctx context.Context, spec PocketSpec) (PocketPlan, error) {
	inventories := s.engineInventory(ctx)
	nodeID := ""
	var packages []HostRuntimePackage
	if s != nil && s.store != nil {
		if identity, err := s.store.LocalIdentity(); err == nil {
			nodeID = identity.NodeID
			if control := s.store.ControlPlane(); control != nil {
				if inventory, inventoryErr := control.GetHostRuntimeInventory(nodeID); inventoryErr == nil {
					packages = append(packages, inventory.Packages...)
					packages = append(packages, inventory.Computer.Packages...)
				}
			}
		}
	}
	candidates := pocketEngineCandidatesFromRuntime(inventories, nodeID, packages)
	return s.planner.PlanWithCandidates(spec, candidates)
}

// resolveDistributedPocketContainerFoundations resolves each portable
// container Item against this Computer only. It never chooses a peer or
// changes a placement; the existing signed Load placement flow retains that
// authority. A receiving Computer can therefore prepare an inert Item and
// start it only after admitting its signed command.
func (s *Supervisor) resolveDistributedPocketContainerFoundations(ctx context.Context, pocket PocketRecord) error {
	control := s.store.ControlPlane()
	if control == nil {
		return nil
	}
	for _, item := range pocket.Items {
		if item.Kind != PocketItemContainer {
			continue
		}
		state := PocketContainerRuntime{}
		itemSpec := PocketSpec{Name: pocket.PocketID, Volumes: map[string]PocketVolumeSpec{}, Items: map[string]PocketItem{item.ID: cloneCompositionItem(item)}}
		if pocket.Composition != nil {
			itemSpec.Volumes = clonePocketVolumeSpecs(pocket.Composition.Volumes)
		}
		plan, planErr := s.planPocket(ctx, itemSpec)
		if planErr != nil {
			activation := s.ensurePocketContainerRuntimeReady(ctx, pocket, itemSpec)
			if activation.RequiresApproval {
				state = PocketContainerRuntime{Status: string(StatusApprovalRequired), Message: activation.Message}
				if _, err := s.store.SetPocketItemContainerRuntime(pocket.PocketID, item.ID, state); err != nil {
					return err
				}
				continue
			}
			if activation.Ready {
				plan, planErr = s.planPocket(ctx, itemSpec)
			}
			if planErr != nil && activation.Attempted {
				state = PocketContainerRuntime{Status: string(StatusBlocked), Message: formatPackageActivationFailure(activation, planErr)}
				if _, err := s.store.SetPocketItemContainerRuntime(pocket.PocketID, item.ID, state); err != nil {
					return err
				}
				continue
			}
		}
		if planErr != nil {
			state = PocketContainerRuntime{Status: string(StatusBlocked), Message: "container execution is blocked: " + planErr.Error()}
		} else if len(plan.Items) != 1 {
			state = PocketContainerRuntime{Status: string(StatusBlocked), Message: "container execution is blocked: kernel returned no single Item placement"}
		} else if capacityErr := control.ValidateLocalOCIResourceCapacity(item.Resources); capacityErr != nil {
			state = PocketContainerRuntime{Status: string(StatusBlocked), Message: "container execution is blocked: " + capacityErr.Error(), EngineID: plan.Items[0].EngineID, Resolution: plan.Items[0].Resolution}
		} else if resolved, resolveErr := control.ResolveLocalOCIContainerRuntime(plan.Items[0].EngineID); resolveErr != nil {
			state = PocketContainerRuntime{Status: string(StatusBlocked), Message: "container execution is blocked: " + resolveErr.Error(), EngineID: plan.Items[0].EngineID, Resolution: plan.Items[0].Resolution}
		} else {
			state = resolved
			state.Resolution = plan.Items[0].Resolution
		}
		if _, err := s.store.SetPocketItemContainerRuntime(pocket.PocketID, item.ID, state); err != nil {
			return err
		}
	}
	return nil
}

// resolvePocketContainerFoundations connects each planner-selected OCI engine
// to the Computer graph before the composition creates any Container Loads.
// It deliberately does not add that Computer-specific selection to the Pocket
// document: the choice is observed runtime state, so the same YAML remains
// portable across Computers and engines.
func (s *Supervisor) resolvePocketContainerFoundations(pocket PocketRecord, plan PocketPlan) bool {
	control := s.store.ControlPlane()
	if control == nil {
		// A Store without a control plane is used by the small standalone
		// runtime; retain its existing local planner behaviour.
		return true
	}
	ready := true
	for _, planned := range plan.Items {
		state, err := control.ResolveLocalOCIContainerRuntime(planned.EngineID)
		if err == nil {
			for _, item := range pocket.Items {
				if item.ID == planned.ItemID {
					err = control.ValidateLocalOCIResourceCapacity(item.Resources)
					break
				}
			}
		}
		if err != nil {
			state = PocketContainerRuntime{
				Status:   string(StatusBlocked),
				Message:  "container execution is blocked: " + err.Error(),
				EngineID: planned.EngineID,
			}
			ready = false
		}
		if _, setErr := s.store.SetPocketItemContainerRuntime(pocket.PocketID, planned.ItemID, state); setErr != nil {
			ready = false
		}
	}
	return ready
}

func (s *Supervisor) blockPocketContainerFoundations(pocket PocketRecord, message string) {
	for _, item := range pocket.Items {
		if item.Kind != PocketItemContainer {
			continue
		}
		_, _ = s.store.SetPocketItemContainerRuntime(pocket.PocketID, item.ID, PocketContainerRuntime{
			Status:  string(StatusBlocked),
			Message: message,
		})
	}
}
