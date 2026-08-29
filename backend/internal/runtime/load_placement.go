package runtime

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	packageprotocol "github.com/akive/xallet/backend/protocol"
	"github.com/google/uuid"
)

const runtimeInventoryFreshness = 2 * time.Minute

// ErrCrossComputerStoragePlacement is returned when a Load with an attached
// local XSI storage Core is asked to move away from the Computer that owns
// that storage. Xallet has host-local and engine-local storage today, but it
// does not yet have an export, import, or replication transport between
// Computers. Treating such a move as ordinary placement would lose the
// storage boundary (and can lose data), so it is deliberately a conflict.
var ErrCrossComputerStoragePlacement = errors.New("cross-Computer storage placement is not supported")

// ErrCrossComputerNetworkPlacement is returned when a Pocket Item with a
// local XNI network Core is moved beyond the Computer (or native runtime) that
// provides that network. Xallet's gateway and .xt names currently connect
// engines on one Computer; an entity-wide peer tunnel is a later XNI driver.
var ErrCrossComputerNetworkPlacement = errors.New("cross-Computer network placement is not supported")

func loadPlacementResolutionCandidate(node NodeRecord, engine EngineInventory, priority int) packagekernel.ResolutionCandidate {
	capabilities := []string{"container.create", "oci.containers", "runtime.oci." + string(engine.EngineID)}
	capabilities = append(capabilities, engine.Capabilities...)
	return packagekernel.ResolutionCandidate{
		PackageID: ociPackageID(engine.EngineID),
		PackageRoles: []packageprotocol.Role{
			packageprotocol.RoleManager,
			packageprotocol.RoleBuilder,
		},
		NodeID: node.NodeID, Priority: priority,
		ManagerPackageID: ociPackageID(engine.EngineID),
		BuilderPackageID: ociPackageID(engine.EngineID),
		Capabilities:     uniqueSortedStrings(capabilities),
		Status:           "available",
		Health:           enginePlacementHealth(engine),
		Trust:            string(node.TrustLevel),
	}
}

func loadPlacementResolutionKey(packageID, nodeID string) string {
	return strings.TrimSpace(packageID) + "\x00" + strings.TrimSpace(nodeID)
}

const workerPlacementCapability = "worker.apply"

func isWorkerPlacementDriver(driver *Driver) bool {
	return driver != nil && driver.Kind == DriverProcess && strings.TrimSpace(driver.Package) != ""
}

func placementDriverSupported(driver *Driver) bool {
	return driver != nil && (driver.Kind == DriverOCI || isWorkerPlacementDriver(driver))
}

func workerPlacementPackageCapabilities(pkg HostRuntimePackage) []string {
	capabilities := append([]string(nil), pkg.Capabilities...)
	for _, capability := range pkg.Capabilities {
		if strings.TrimSpace(capability) == "apply" || strings.TrimSpace(capability) == workerPlacementCapability {
			capabilities = append(capabilities, workerPlacementCapability)
		}
	}
	return uniqueSortedStrings(capabilities)
}

func workerPlacementResolutionCandidate(node NodeRecord, pkg HostRuntimePackage, builderPackageID string, priority int) packagekernel.ResolutionCandidate {
	roles := make([]packageprotocol.Role, 0, len(pkg.Roles))
	for _, role := range pkg.Roles {
		roles = append(roles, packageprotocol.Role(role))
	}
	status := strings.TrimSpace(pkg.Status)
	if status == "" {
		status = "available"
	}
	return packagekernel.ResolutionCandidate{
		PackageID: pkg.ID, PackageRoles: roles, NodeID: node.NodeID, Priority: priority,
		BuilderPackageID: strings.TrimSpace(builderPackageID), Capabilities: workerPlacementPackageCapabilities(pkg), Status: status,
		Health: "healthy", Trust: string(node.TrustLevel),
	}
}

func findWorkerPlacementPackage(inventory HostRuntimeInventory, driver *Driver) (HostRuntimePackage, string) {
	for _, pkg := range inventory.Packages {
		if pkg.ID != strings.TrimSpace(driver.Package) {
			continue
		}
		hasWorkerRole := false
		for _, role := range pkg.Roles {
			if role == PackageRoleWorker {
				hasWorkerRole = true
				break
			}
		}
		if !hasWorkerRole {
			return HostRuntimePackage{}, "observed Package is not a Worker Package"
		}
		if version := strings.TrimSpace(driver.PluginVersion); version != "" && strings.TrimSpace(pkg.Version) != "" && version != pkg.Version {
			return HostRuntimePackage{}, "observed Worker Package version does not match the requested version"
		}
		capabilities := workerPlacementPackageCapabilities(pkg)
		for _, capability := range capabilities {
			if capability == workerPlacementCapability {
				status := strings.ToLower(strings.TrimSpace(pkg.Status))
				if status == "blocked" || status == "failed" || status == "disabled" || status == "unavailable" {
					return HostRuntimePackage{}, "Worker Package is unavailable"
				}
				pkg.Capabilities = capabilities
				return pkg, "observed Worker Package provides worker.apply"
			}
		}
		return HostRuntimePackage{}, "Worker Package does not provide worker.apply"
	}
	return HostRuntimePackage{}, "requested Worker Package is not observed on Computer"
}

type workerPlacementCandidate struct {
	view             LoadPlacementCandidate
	packageRef       HostRuntimePackage
	builderPackageID string
	node             NodeRecord
	trust            NodeTrustLevel
	lastSeen         time.Time
	cpuPercent       float64
	memory           uint64
	metrics          bool
	cpuLimit         float64
	memoryCap        uint64
}

func (c *ControlPlane) AssessWorkerLoadPlacement(load Manifest, driver *Driver, input LoadPlacementInput) (LoadPlacementAssessment, error) {
	assessment := LoadPlacementAssessment{LoadID: load.ID, Candidates: []LoadPlacementCandidate{}, CheckedAt: c.now()}
	if !isWorkerPlacementDriver(driver) {
		assessment.BlockedReason = "Load does not have a direct Worker Package"
		return assessment, nil
	}
	if input.GuestComputerID != "" {
		assessment.BlockedReason = "direct Worker placement cannot target a guest Computer"
		return assessment, nil
	}
	entity, err := c.GetEntity()
	if err != nil {
		return assessment, err
	}
	inventories, err := c.ListHostRuntimeInventories()
	if err != nil {
		return assessment, err
	}
	eligible := []workerPlacementCandidate{}
	for _, inventory := range inventories {
		if inventory.EntityID != entity.ID {
			continue
		}
		view := LoadPlacementCandidate{ComputerNodeID: inventory.NodeID, PackageID: strings.TrimSpace(driver.Package)}
		view.Capacity = placementCapacity(driver, inventory.Computer)
		if !runtimeInventoryObservedFresh(inventory.ObservedAt, assessment.CheckedAt) {
			view.Reason = "runtime inventory is stale"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		node, found := c.store.GetNode(inventory.NodeID)
		if !found || !isRuntimePeer(node) {
			view.Reason = "node is not an eligible host Computer"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		if node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted {
			view.Reason = "host Computer is not paired or trusted"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		if input.PreferredNodeID != "" && node.NodeID != input.PreferredNodeID {
			view.Reason = "not the requested Computer"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		if loadPlacementNodeExcluded(node.NodeID, input) {
			view.Reason = "Computer is excluded from this placement"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		if capacityErr := validateComputerResourceCapacity(driver.Resources, inventory.Computer); capacityErr != nil {
			view.Reason = capacityErr.Error()
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		pkg, reason := findWorkerPlacementPackage(inventory, driver)
		if pkg.ID == "" {
			view.Reason = reason
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		requirements, requirementErr := builderRequirementsForCapabilities(load.Capabilities)
		if requirementErr != nil {
			view.Reason = "invalid Worker Builder requirement: " + requirementErr.Error()
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		builderPackageID, builderReason := resolveBuilderPackagesForInventory(inventory, requirements)
		if builderReason != "" {
			view.Reason = builderReason
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		view.BuilderPackageID = builderPackageID
		if constraintErr := c.validateLoadPlacementCoreAnchorsWithInput(load.ID, node.NodeID, EngineID(""), "", input); constraintErr != nil {
			view.Reason = constraintErr.Error()
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		view.Eligible = true
		view.Reason = reason
		assessment.Candidates = append(assessment.Candidates, view)
		eligible = append(eligible, workerPlacementCandidate{
			view: view, packageRef: pkg, builderPackageID: builderPackageID, node: node, trust: node.TrustLevel, lastSeen: node.LastSeen,
			cpuPercent: inventory.Computer.Health.ManagedCPUPercent + inventory.Computer.Health.ExternalCPUPercent,
			memory:     inventory.Computer.Health.ManagedMemoryBytes + inventory.Computer.Health.ExternalMemoryBytes,
			metrics:    inventory.Computer.Health.ResourcePressureKnown, cpuLimit: computerCPUCapacity(inventory.Computer),
			memoryCap: inventory.Computer.MemoryCapacityBytes,
		})
	}
	if len(eligible) == 0 {
		assessment.BlockedReason = "no trusted host observes the requested Worker Package"
		if trail, resolveErr := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{ID: "placement:" + load.ID, Capability: workerPlacementCapability}, nil); resolveErr == nil {
			assessment.Resolution = trail
		}
		return assessment, nil
	}
	sort.Slice(eligible, func(i, j int) bool {
		left, right := eligible[i], eligible[j]
		if left.trust != right.trust {
			return left.trust == NodeTrustTrusted
		}
		if left.metrics != right.metrics {
			return left.metrics
		}
		if left.metrics {
			if left.cpuLimit > 0 && right.cpuLimit > 0 {
				leftCPU, rightCPU := left.cpuPercent/left.cpuLimit, right.cpuPercent/right.cpuLimit
				if leftCPU != rightCPU {
					return leftCPU < rightCPU
				}
			} else if left.cpuPercent != right.cpuPercent {
				return left.cpuPercent < right.cpuPercent
			}
			if left.memoryCap > 0 && right.memoryCap > 0 {
				leftMemory, rightMemory := float64(left.memory)/float64(left.memoryCap), float64(right.memory)/float64(right.memoryCap)
				if leftMemory != rightMemory {
					return leftMemory < rightMemory
				}
			} else if left.memory != right.memory {
				return left.memory < right.memory
			}
		}
		if !left.lastSeen.Equal(right.lastSeen) {
			return left.lastSeen.After(right.lastSeen)
		}
		return left.view.ComputerNodeID < right.view.ComputerNodeID
	})
	resolutionCandidates := make([]packagekernel.ResolutionCandidate, 0, len(eligible))
	byKey := make(map[string]LoadPlacementCandidate, len(eligible))
	for index, value := range eligible {
		candidate := workerPlacementResolutionCandidate(value.node, value.packageRef, value.builderPackageID, len(eligible)-index)
		resolutionCandidates = append(resolutionCandidates, candidate)
		byKey[loadPlacementResolutionKey(candidate.PackageID, candidate.NodeID)] = value.view
	}
	trail, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{ID: "placement:" + load.ID, Capability: workerPlacementCapability}, resolutionCandidates)
	if err != nil {
		return assessment, err
	}
	assessment.Resolution = trail
	if trail.Status != packagekernel.ResolutionResolved {
		assessment.BlockedReason = "no eligible Worker Package/Computer can provide worker.apply"
		return assessment, nil
	}
	selected, found := byKey[loadPlacementResolutionKey(trail.SelectedPackageID, trail.SelectedNodeID)]
	if !found {
		assessment.BlockedReason = "kernel selected an unknown Worker placement candidate"
		return assessment, nil
	}
	assessment.Selected = &selected
	return assessment, nil
}

func (c *ControlPlane) PlanWorkerLoadPlacement(load Manifest, driver *Driver, input LoadPlacementInput) (LoadPlacement, error) {
	assessment, err := c.AssessWorkerLoadPlacement(load, driver, input)
	if err != nil {
		return LoadPlacement{}, err
	}
	if assessment.Selected == nil {
		if assessment.BlockedReason != "" {
			return LoadPlacement{}, errors.New(assessment.BlockedReason)
		}
		return LoadPlacement{}, errors.New("kernel could not resolve Worker placement")
	}
	entity, err := c.GetEntity()
	if err != nil {
		return LoadPlacement{}, err
	}
	now := c.now()
	placement := LoadPlacement{
		LoadID: load.ID, PocketID: c.store.PocketIDForLoad(load.ID), ServiceID: load.ServiceID,
		EntityID: entity.ID, TargetNodeID: assessment.Selected.ComputerNodeID,
		PackageID: assessment.Selected.PackageID, Revision: 1, Status: LoadPlacementPlanned,
		Reason: assessment.Selected.Reason, CreatedAt: now, UpdatedAt: now,
	}
	if existing, getErr := c.GetLoadPlacement(load.ID); getErr == nil {
		placement.Revision = existing.Revision + 1
		placement.CreatedAt = existing.CreatedAt
	}
	if err := c.validateLoadPlacementCoreAnchorsWithInput(load.ID, placement.TargetNodeID, EngineID(""), "", input); err != nil {
		return LoadPlacement{}, err
	}
	if err := c.applyLoadPlacement(placement); err != nil {
		return LoadPlacement{}, err
	}
	c.audit(entity.ID, "LOAD_PLACEMENT_RESOLVED", load.ID, map[string]any{
		"resolution": assessment.Resolution, "targetNodeId": placement.TargetNodeID, "packageId": placement.PackageID,
	})
	c.audit(entity.ID, "LOAD_PLACEMENT_UPDATED", load.ID, map[string]any{
		"targetNodeId": placement.TargetNodeID, "packageId": placement.PackageID, "revision": placement.Revision,
	})
	c.control("LOAD_PLACEMENT_UPDATED", entity.ID, map[string]any{"loadId": load.ID})
	return placement, nil
}

// AssessLoadPlacement is the planner's read-only Computer view. It evaluates
// the same fresh inventory, trust, capacity, runtime, and Pocket-Core
// boundaries used by placement, but never writes a placement record.
func (c *ControlPlane) AssessLoadPlacement(load Manifest, driver *Driver, input LoadPlacementInput) (LoadPlacementAssessment, error) {
	assessment := LoadPlacementAssessment{LoadID: load.ID, Candidates: []LoadPlacementCandidate{}, CheckedAt: c.now()}
	if isWorkerPlacementDriver(driver) {
		return c.AssessWorkerLoadPlacement(load, driver, input)
	}
	if driver == nil || driver.Kind != DriverOCI {
		assessment.BlockedReason = "Load does not have an OCI runtime definition"
		return assessment, nil
	}
	if input.GuestComputerID != "" {
		assessment.BlockedReason = "guest Computer placement requires an explicit guest Computer selection"
		return assessment, nil
	}
	entity, err := c.GetEntity()
	if err != nil {
		return assessment, err
	}
	inventories, err := c.ListHostRuntimeInventories()
	if err != nil {
		return assessment, err
	}
	type candidate struct {
		view           LoadPlacementCandidate
		node           NodeRecord
		engine         EngineInventory
		trust          NodeTrustLevel
		lastSeen       time.Time
		cpuPercent     float64
		memoryBytes    uint64
		metrics        bool
		cpuCapacity    float64
		memoryCapacity uint64
	}
	eligible := []candidate{}
	for _, inventory := range inventories {
		if inventory.EntityID != entity.ID {
			continue
		}
		view := LoadPlacementCandidate{ComputerNodeID: inventory.NodeID}
		view.Capacity = placementCapacity(driver, inventory.Computer)
		if !runtimeInventoryObservedFresh(inventory.ObservedAt, assessment.CheckedAt) {
			view.Reason = "runtime inventory is stale"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		node, found := c.store.GetNode(inventory.NodeID)
		if !found || !isRuntimePeer(node) {
			view.Reason = "node is not an eligible host Computer"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		if node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted {
			view.Reason = "host Computer is not paired or trusted"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		if input.PreferredNodeID != "" && node.NodeID != input.PreferredNodeID {
			view.Reason = "not the requested Computer"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		if loadPlacementNodeExcluded(node.NodeID, input) {
			view.Reason = "Computer is excluded from this placement"
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		if capacityErr := validateComputerResourceCapacity(driver.Resources, inventory.Computer); capacityErr != nil {
			view.Reason = capacityErr.Error()
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		available := map[EngineID]EngineInventory{}
		for _, engine := range inventory.Engines {
			if engine.Available {
				available[engine.EngineID] = cloneEngineInventory(engine)
			}
		}
		engine, reason, selectErr := selectEngine(ociPlacementItem(driver), available)
		if selectErr != nil {
			view.Reason = selectErr.Error()
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		view.EngineID = engine.EngineID
		if constraintErr := c.validateLoadPlacementCoreAnchors(load.ID, node.NodeID, engine.EngineID, ""); constraintErr != nil {
			view.Reason = constraintErr.Error()
			assessment.Candidates = append(assessment.Candidates, view)
			continue
		}
		view.Eligible = true
		view.Reason = reason
		assessment.Candidates = append(assessment.Candidates, view)
		eligible = append(eligible, candidate{
			view: view, node: node, engine: engine, trust: node.TrustLevel, lastSeen: node.LastSeen,
			cpuPercent:  inventory.Computer.Health.ManagedCPUPercent + inventory.Computer.Health.ExternalCPUPercent,
			memoryBytes: inventory.Computer.Health.ManagedMemoryBytes + inventory.Computer.Health.ExternalMemoryBytes,
			metrics:     inventory.Computer.Health.ResourcePressureKnown, cpuCapacity: computerCPUCapacity(inventory.Computer),
			memoryCapacity: inventory.Computer.MemoryCapacityBytes,
		})
	}
	if len(eligible) == 0 {
		assessment.BlockedReason = "no trusted host has a fresh compatible runtime inventory"
		if trail, resolveErr := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
			ID: "placement:" + load.ID, Capability: "container.create",
		}, nil); resolveErr == nil {
			assessment.Resolution = trail
		}
		return assessment, nil
	}
	sort.Slice(eligible, func(i, j int) bool {
		left, right := eligible[i], eligible[j]
		if left.trust != right.trust {
			return left.trust == NodeTrustTrusted
		}
		if left.metrics != right.metrics {
			return left.metrics
		}
		if left.metrics {
			if left.cpuCapacity > 0 && right.cpuCapacity > 0 {
				leftCPU, rightCPU := left.cpuPercent/left.cpuCapacity, right.cpuPercent/right.cpuCapacity
				if leftCPU != rightCPU {
					return leftCPU < rightCPU
				}
			} else if left.cpuPercent != right.cpuPercent {
				return left.cpuPercent < right.cpuPercent
			}
			if left.memoryCapacity > 0 && right.memoryCapacity > 0 {
				leftMemory, rightMemory := float64(left.memoryBytes)/float64(left.memoryCapacity), float64(right.memoryBytes)/float64(right.memoryCapacity)
				if leftMemory != rightMemory {
					return leftMemory < rightMemory
				}
			} else if left.memoryBytes != right.memoryBytes {
				return left.memoryBytes < right.memoryBytes
			}
		}
		if !left.lastSeen.Equal(right.lastSeen) {
			return left.lastSeen.After(right.lastSeen)
		}
		return left.view.ComputerNodeID < right.view.ComputerNodeID
	})
	resolutionCandidates := make([]packagekernel.ResolutionCandidate, 0, len(eligible))
	byKey := make(map[string]LoadPlacementCandidate, len(eligible))
	for index, value := range eligible {
		priority := len(eligible) - index
		candidate := loadPlacementResolutionCandidate(value.node, value.engine, priority)
		resolutionCandidates = append(resolutionCandidates, candidate)
		byKey[loadPlacementResolutionKey(candidate.PackageID, candidate.NodeID)] = value.view
	}
	trail, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: "placement:" + load.ID, Capability: "container.create",
	}, resolutionCandidates)
	if err != nil {
		return assessment, err
	}
	assessment.Resolution = trail
	if trail.Status != packagekernel.ResolutionResolved {
		assessment.BlockedReason = "no eligible Package/Node can provide container.create"
		return assessment, nil
	}
	selected, found := byKey[loadPlacementResolutionKey(trail.SelectedPackageID, trail.SelectedNodeID)]
	if !found {
		assessment.BlockedReason = "kernel selected an unknown placement candidate"
		return assessment, nil
	}
	assessment.Selected = &selected
	return assessment, nil
}

func (c *ControlPlane) PlanLoadPlacement(
	load Manifest,
	driver *Driver,
	input LoadPlacementInput,
) (LoadPlacement, error) {
	if isWorkerPlacementDriver(driver) {
		return c.PlanWorkerLoadPlacement(load, driver, input)
	}
	if input.GuestComputerID != "" {
		return c.PlanGuestLoadPlacement(load, driver, input.GuestComputerID, input)
	}
	entity, err := c.GetEntity()
	if err != nil {
		return LoadPlacement{}, err
	}
	inventories, err := c.ListHostRuntimeInventories()
	if err != nil {
		return LoadPlacement{}, err
	}
	type candidate struct {
		node                NodeRecord
		engine              EngineInventory
		reason              string
		cpuPercent          float64
		memoryBytes         uint64
		metrics             bool
		cpuCapacity         float64
		memoryCapacityBytes uint64
	}
	candidates := []candidate{}
	rejections := []string{}
	var firstCoreConstraint error
	for _, inventory := range inventories {
		if inventory.EntityID != entity.ID {
			continue
		}
		if !runtimeInventoryObservedFresh(inventory.ObservedAt, c.now()) {
			rejections = append(rejections, "Computer "+inventory.NodeID+" has stale runtime inventory")
			continue
		}
		node, ok := c.store.GetNode(inventory.NodeID)
		if !ok || !isRuntimePeer(node) ||
			(node.TrustLevel != NodeTrustPaired && node.TrustLevel != NodeTrustTrusted) {
			continue
		}
		if input.PreferredNodeID != "" && node.NodeID != input.PreferredNodeID {
			continue
		}
		if loadPlacementNodeExcluded(node.NodeID, input) {
			continue
		}
		if capacityErr := validateComputerResourceCapacity(driver.Resources, inventory.Computer); capacityErr != nil {
			rejections = append(rejections, "Computer "+node.NodeID+": "+capacityErr.Error())
			continue
		}
		available := map[EngineID]EngineInventory{}
		for _, engine := range inventory.Engines {
			if engine.Available {
				available[engine.EngineID] = cloneEngineInventory(engine)
			}
		}
		engine, reason, selectErr := selectEngine(ociPlacementItem(driver), available)
		if selectErr == nil {
			if constraintErr := c.validateLoadPlacementCoreAnchorsWithInput(load.ID, node.NodeID, engine.EngineID, "", input); constraintErr != nil {
				if firstCoreConstraint == nil {
					firstCoreConstraint = constraintErr
				}
				rejections = append(rejections, "Computer "+node.NodeID+": "+constraintErr.Error())
				continue
			}
			candidates = append(candidates, candidate{
				node: node, engine: engine, reason: reason,
				cpuPercent:          inventory.Computer.Health.ManagedCPUPercent + inventory.Computer.Health.ExternalCPUPercent,
				memoryBytes:         inventory.Computer.Health.ManagedMemoryBytes + inventory.Computer.Health.ExternalMemoryBytes,
				metrics:             inventory.Computer.Health.ResourcePressureKnown,
				cpuCapacity:         computerCPUCapacity(inventory.Computer),
				memoryCapacityBytes: inventory.Computer.MemoryCapacityBytes,
			})
		} else {
			rejections = append(rejections, "Computer "+node.NodeID+": "+selectErr.Error())
		}
	}
	if len(candidates) == 0 {
		if firstCoreConstraint != nil {
			return LoadPlacement{}, firstCoreConstraint
		}
		if len(rejections) > 0 {
			return LoadPlacement{}, fmt.Errorf("no trusted host has a fresh compatible runtime inventory: %s", strings.Join(rejections, "; "))
		}
		return LoadPlacement{}, errors.New("no trusted host has a fresh compatible runtime inventory")
	}
	sort.Slice(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if left.node.TrustLevel != right.node.TrustLevel {
			return left.node.TrustLevel == NodeTrustTrusted
		}
		if left.metrics != right.metrics {
			return left.metrics
		}
		if left.metrics {
			if left.cpuCapacity > 0 && right.cpuCapacity > 0 {
				leftCPU, rightCPU := left.cpuPercent/left.cpuCapacity, right.cpuPercent/right.cpuCapacity
				if leftCPU != rightCPU {
					return leftCPU < rightCPU
				}
			} else if left.cpuPercent != right.cpuPercent {
				return left.cpuPercent < right.cpuPercent
			}
		}
		if left.metrics {
			if left.memoryCapacityBytes > 0 && right.memoryCapacityBytes > 0 {
				leftMemory := float64(left.memoryBytes) / float64(left.memoryCapacityBytes)
				rightMemory := float64(right.memoryBytes) / float64(right.memoryCapacityBytes)
				if leftMemory != rightMemory {
					return leftMemory < rightMemory
				}
			} else if left.memoryBytes != right.memoryBytes {
				return left.memoryBytes < right.memoryBytes
			}
		}
		if !left.node.LastSeen.Equal(right.node.LastSeen) {
			return left.node.LastSeen.After(right.node.LastSeen)
		}
		return left.node.NodeID < right.node.NodeID
	})
	selected := candidates[0]
	resolutionCandidates := make([]packagekernel.ResolutionCandidate, 0, len(candidates))
	byKey := make(map[string]candidate, len(candidates))
	for index, value := range candidates {
		priority := len(candidates) - index
		resolvedCandidate := loadPlacementResolutionCandidate(value.node, value.engine, priority)
		resolutionCandidates = append(resolutionCandidates, resolvedCandidate)
		byKey[loadPlacementResolutionKey(resolvedCandidate.PackageID, resolvedCandidate.NodeID)] = value
	}
	resolution, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: "placement:" + load.ID, Capability: "container.create",
	}, resolutionCandidates)
	if err != nil {
		return LoadPlacement{}, err
	}
	if resolution.Status != packagekernel.ResolutionResolved {
		return LoadPlacement{}, fmt.Errorf("kernel could not resolve container.create placement for Load %s", load.ID)
	}
	selected, found := byKey[loadPlacementResolutionKey(resolution.SelectedPackageID, resolution.SelectedNodeID)]
	if !found {
		return LoadPlacement{}, errors.New("kernel selected an unknown Load placement candidate")
	}
	if err := c.validateLoadPlacementCoreAnchorsWithInput(load.ID, selected.node.NodeID, selected.engine.EngineID, "", input); err != nil {
		return LoadPlacement{}, err
	}
	now := c.now()
	placement := LoadPlacement{
		LoadID:       load.ID,
		PocketID:     c.store.PocketIDForLoad(load.ID),
		ServiceID:    load.ServiceID,
		EntityID:     entity.ID,
		TargetNodeID: selected.node.NodeID,
		EngineID:     selected.engine.EngineID,
		Revision:     1,
		Status:       LoadPlacementPlanned,
		Reason:       selected.reason,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if existing, getErr := c.GetLoadPlacement(load.ID); getErr == nil {
		placement.Revision = existing.Revision + 1
		placement.CreatedAt = existing.CreatedAt
	}
	if err := c.applyLoadPlacement(placement); err != nil {
		return LoadPlacement{}, err
	}
	c.audit(entity.ID, "LOAD_PLACEMENT_RESOLVED", load.ID, map[string]any{
		"resolution":   resolution,
		"targetNodeId": placement.TargetNodeID,
		"engineId":     placement.EngineID,
	})
	c.audit(entity.ID, "LOAD_PLACEMENT_UPDATED", load.ID, map[string]any{
		"targetNodeId":     placement.TargetNodeID,
		"guestComputerId":  placement.GuestComputerID,
		"engineId":         placement.EngineID,
		"revision":         placement.Revision,
		"storageHandoffId": strings.TrimSpace(input.StorageHandoffID),
		"targetVolumeId":   strings.TrimSpace(input.TargetVolumeID),
	})
	c.control("LOAD_PLACEMENT_UPDATED", entity.ID, map[string]any{"loadId": load.ID})
	return placement, nil
}

// handleLoadPlacementMove completes the control-plane half of an explicit
// transferable-local storage move. The archive transfer and restore happen
// before this request; the existing placement dispatch endpoint remains a
// separate, approval-aware action for starting the Load.
func (s *Server) handleLoadPlacementMove(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input LoadPlacementMoveInput
	if !decodeBody(w, r, &input) {
		return
	}
	input.TargetNodeID = strings.TrimSpace(input.TargetNodeID)
	input.TargetVolumeID = strings.TrimSpace(input.TargetVolumeID)
	input.StorageHandoffID = strings.TrimSpace(input.StorageHandoffID)
	if input.TargetNodeID == "" || input.TargetVolumeID == "" || input.StorageHandoffID == "" {
		http.Error(w, "targetNodeId, targetVolumeId, and storageHandoffId are required", http.StatusBadRequest)
		return
	}
	driver, err := s.supervisor.driverFor(load)
	if err != nil || driver.Kind != DriverOCI {
		http.Error(w, "load does not have an OCI runtime definition", http.StatusUnprocessableEntity)
		return
	}
	placement, err := control.PlanLoadPlacement(load, driver, LoadPlacementInput{
		PreferredNodeID:  input.TargetNodeID,
		StorageHandoffID: input.StorageHandoffID,
		TargetVolumeID:   input.TargetVolumeID,
	})
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, LoadPlacementMoveResult{Placement: placement, StorageHandoffID: input.StorageHandoffID, TargetVolumeID: input.TargetVolumeID}, http.StatusOK)
}

// validateComputerResourceCapacity rejects only requests that exceed a
// capacity the Computer has explicitly observed. Missing capacity remains an
// unknown, not an invented limit, so heterogeneous or older Computers remain
// eligible when Xallet cannot prove a request is impossible.
func validateComputerResourceCapacity(resources ResourceSpec, computer Computer) error {
	if requested, ok := parseResourceCPUCount(resources.CPUs); ok && computerCPUCapacity(computer) > 0 && requested > computerCPUCapacity(computer) {
		return fmt.Errorf("requested CPU limit %s exceeds Computer capacity %.3g", resources.CPUs, computerCPUCapacity(computer))
	}
	if requested, ok := parseResourceMemoryBytes(resources.Memory); ok && computer.MemoryCapacityBytes > 0 && requested > computer.MemoryCapacityBytes {
		return fmt.Errorf("requested memory limit %s exceeds Computer capacity", resources.Memory)
	}
	return nil
}

func placementCapacity(driver *Driver, computer Computer) *LoadPlacementCapacity {
	if driver == nil {
		return nil
	}
	capacity := &LoadPlacementCapacity{
		CPUCapacity:         computerCPUCapacity(computer),
		MemoryCapacityBytes: computer.MemoryCapacityBytes,
		ManagedCPUPercent:   computer.Health.ManagedCPUPercent,
		ManagedMemoryBytes:  computer.Health.ManagedMemoryBytes,
		PressureKnown:       computer.Health.ResourcePressureKnown,
		PressureReason:      computer.Health.ResourcePressureReason,
	}
	if requested, ok := parseResourceCPUCount(driver.Resources.CPUs); ok {
		capacity.RequestedCPU = requested
	}
	if requested, ok := parseResourceMemoryBytes(driver.Resources.Memory); ok {
		capacity.RequestedMemoryBytes = requested
	}
	return capacity
}

func computerCPUCapacity(computer Computer) float64 {
	if computer.CPUCapacity > 0 {
		return computer.CPUCapacity
	}
	return float64(computer.CPUCount)
}

func parseResourceCPUCount(value string) (float64, bool) {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	return parsed, err == nil && parsed > 0
}

func parseResourceMemoryBytes(value string) (uint64, bool) {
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
	if err != nil || number <= 0 {
		return 0, false
	}
	suffix := strings.ToLower(strings.TrimSpace(value[index:]))
	multipliers := map[string]float64{
		"b": 1,
		"k": 1 << 10, "kb": 1000, "kib": 1 << 10,
		"m": 1 << 20, "mb": 1000 * 1000, "mib": 1 << 20,
		"g": 1 << 30, "gb": 1000 * 1000 * 1000, "gib": 1 << 30,
		"t": 1 << 40, "tb": 1000 * 1000 * 1000 * 1000, "tib": 1 << 40,
	}
	multiplier, known := multipliers[suffix]
	if !known || number > float64(^uint64(0))/multiplier {
		return 0, false
	}
	return uint64(number * multiplier), true
}

// PlanGuestLoadPlacement selects only the trusted host node bound to the
// requested guest Computer. It does not fall back to another compatible host:
// choosing a different Computer is a separate placement decision.
func (c *ControlPlane) PlanGuestLoadPlacement(load Manifest, driver *Driver, guestComputerID string, placementInput LoadPlacementInput) (LoadPlacement, error) {
	if driver == nil || driver.Kind != DriverOCI {
		return LoadPlacement{}, errors.New("guest placement requires an OCI runtime definition")
	}
	guestComputerID = strings.TrimSpace(guestComputerID)
	if guestComputerID == "" {
		return LoadPlacement{}, errors.New("guest Computer id is required")
	}
	entity, err := c.GetEntity()
	if err != nil {
		return LoadPlacement{}, err
	}
	guest, guestInventory, err := c.guestComputerInventory(guestComputerID)
	if err != nil {
		return LoadPlacement{}, err
	}
	if capacityErr := validateComputerResourceCapacity(driver.Resources, guestInventory.Computer); capacityErr != nil {
		return LoadPlacement{}, fmt.Errorf("guest Computer resource capacity: %w", capacityErr)
	}
	available := map[EngineID]EngineInventory{}
	for _, inventory := range guestInventory.Engines {
		if inventory.Available {
			available[inventory.EngineID] = cloneEngineInventory(inventory)
		}
	}
	selected, reason, err := selectEngine(ociPlacementItem(driver), available)
	if err != nil {
		return LoadPlacement{}, fmt.Errorf("guest Computer OCI placement: %w", err)
	}
	resolved, err := resolveOCIContainerRuntime(guestInventory, selected.EngineID)
	if err != nil {
		return LoadPlacement{}, err
	}
	resolved.GuestComputerID = guest.ID
	node, found := c.store.GetNode(resolved.ComputerNodeID)
	if !found || node.EntityID != entity.ID || !isRuntimePeer(node) || node.TrustLevel != NodeTrustTrusted {
		return LoadPlacement{}, errors.New("guest Computer is not bound to a trusted host in this entity")
	}
	if err := c.validateLoadPlacementCoreAnchorsWithInput(load.ID, node.NodeID, resolved.EngineID, guestComputerID, placementInput); err != nil {
		return LoadPlacement{}, err
	}
	resolution, err := packagekernel.ResolveCapability(packagekernel.CapabilityResolutionRequest{
		ID: "placement:" + load.ID, Capability: "container.create",
	}, []packagekernel.ResolutionCandidate{
		loadPlacementResolutionCandidate(node, selected, 1),
	})
	if err != nil {
		return LoadPlacement{}, err
	}
	if resolution.Status != packagekernel.ResolutionResolved ||
		resolution.SelectedPackageID != resolved.PackageID || resolution.SelectedNodeID != node.NodeID {
		return LoadPlacement{}, errors.New("kernel could not resolve guest Computer container.create placement")
	}
	resolved.Resolution = resolution
	now := c.now()
	placement := LoadPlacement{
		LoadID:          load.ID,
		PocketID:        c.store.PocketIDForLoad(load.ID),
		ServiceID:       load.ServiceID,
		EntityID:        entity.ID,
		TargetNodeID:    node.NodeID,
		GuestComputerID: guestComputerID,
		EngineID:        resolved.EngineID,
		Revision:        1,
		Status:          LoadPlacementPlanned,
		Reason:          "selected trusted guest Computer OCI runtime: " + reason,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if existing, getErr := c.GetLoadPlacement(load.ID); getErr == nil {
		placement.Revision = existing.Revision + 1
		placement.CreatedAt = existing.CreatedAt
	}
	if err := c.applyLoadPlacement(placement); err != nil {
		return LoadPlacement{}, err
	}
	if pocketID, item, found := c.store.loadPocketContext(load.ID); found && item.Kind == PocketItemContainer {
		_, _ = c.store.SetPocketItemContainerRuntime(pocketID, item.ID, resolved)
	}
	c.audit(entity.ID, "LOAD_PLACEMENT_RESOLVED", load.ID, map[string]any{
		"resolution": resolution, "targetNodeId": node.NodeID, "guestComputerId": guestComputerID, "engineId": resolved.EngineID,
	})
	c.audit(entity.ID, "LOAD_PLACEMENT_UPDATED", load.ID, map[string]any{
		"targetNodeId": node.NodeID, "guestComputerId": guestComputerID, "engineId": resolved.EngineID, "revision": placement.Revision,
	})
	c.control("LOAD_PLACEMENT_UPDATED", entity.ID, map[string]any{"loadId": load.ID})
	return placement, nil
}

// validateLoadPlacementCoreAnchors keeps the XSI/XNI portability boundary in
// one place for ordinary and guest Computer placement. The ordinary planner
// applies it while it builds candidates, so an anchored Item can still select
// its compatible current Computer when a lower-pressure remote one exists.
func (c *ControlPlane) validateLoadPlacementCoreAnchors(loadID, targetNodeID string, targetEngineID EngineID, targetGuestComputerID string) error {
	return c.validateLoadPlacementCoreAnchorsWithInput(loadID, targetNodeID, targetEngineID, targetGuestComputerID, LoadPlacementInput{})
}

func (c *ControlPlane) validateLoadPlacementCoreAnchorsWithInput(loadID, targetNodeID string, targetEngineID EngineID, targetGuestComputerID string, input LoadPlacementInput) error {
	if err := c.validateLocalStoragePlacement(loadID, targetNodeID, targetEngineID, targetGuestComputerID, input); err != nil {
		return err
	}
	return c.validateLocalNetworkPlacement(loadID, targetNodeID, targetEngineID, targetGuestComputerID)
}

// ociPlacementItem projects the portable OCI requirements of a registry
// Driver into the same PocketItem shape used by the local OCI planner. A
// distributed placement must not select a Computer merely because it can pull
// an image when that runtime cannot honor the workload's limits, devices,
// network, health, or managed-volume lifecycle contract.
func ociPlacementItem(driver *Driver) PocketItem {
	if driver == nil {
		return PocketItem{}
	}
	return PocketItem{
		Image:     driver.Image,
		Platform:  driver.Platform,
		Volumes:   append([]VolumeSpec(nil), driver.Volumes...),
		Networks:  append([]string(nil), driver.Networks...),
		Resources: ResourceSpec{CPUs: driver.Resources.CPUs, Memory: driver.Resources.Memory, PIDsLimit: driver.Resources.PIDsLimit, GPUs: append([]string(nil), driver.Resources.GPUs...)},
		Devices:   append([]DeviceSpec(nil), driver.Devices...),
		Health:    cloneContainerHealthSpec(driver.ContainerHealth),
		Extension: PocketItemExtension{Engine: cloneEnginePlacement(driver.Engine)},
	}
}

// validateLocalStoragePlacement preserves the location of a Pocket Item's
// XSI storage after its first placement. xallet-local storage is anchored to
// one Computer. engine-local storage is anchored to both one Computer and one
// OCI runtime identity. A guest Computer is an additional execution boundary:
// mounting a host directory into another guest is not an implicit storage
// migration either.
//
// The first placement is allowed: that is where local storage is provisioned.
// Only a later change to the anchor is rejected. `transferable-local` has a
// snapshot artifact contract, but stays anchored until an approved peer
// hand-off completes. Other local classes are not implicitly portable.
func (c *ControlPlane) validateLocalStoragePlacement(loadID, targetNodeID string, targetEngineID EngineID, targetGuestComputerID string, input LoadPlacementInput) error {
	pocketID, item, found := c.store.loadPocketItemContext(loadID)
	if !found || len(item.Uses.Storage) == 0 {
		return nil
	}
	existing, err := c.GetLoadPlacement(loadID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	pocket, found := c.store.GetPocketRecord(pocketID)
	if !found {
		return nil
	}
	storage := pocketStorageCores(pocket, item.Uses.Storage)
	storage = localStoragePlacementCores(storage)
	if len(storage) == 0 {
		return nil
	}
	anchored := existing.TargetNodeID != targetNodeID ||
		(existing.GuestComputerID != targetGuestComputerID && (existing.GuestComputerID != "" || targetGuestComputerID != ""))
	for _, core := range storage {
		if core.Class == "engine-local" && existing.EngineID != targetEngineID {
			anchored = true
		}
	}
	if !anchored {
		return nil
	}
	if input.StorageHandoffID != "" || input.TargetVolumeID != "" {
		if err := c.validateVerifiedStorageMove(loadID, targetNodeID, input); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf(
		"%w: Pocket %s Item %s uses %s anchored to Computer %s%s; %s",
		ErrCrossComputerStoragePlacement,
		pocketID,
		item.ID,
		strings.Join(storagePlacementCoreNames(storage), ", "),
		existing.TargetNodeID,
		storagePlacementEngineAnchor(existing, storage),
		storageRelocationRequirement(storage),
	)
}

// validateVerifiedStorageMove is the only path that can release a local XSI
// anchor. It requires a stopped source Load, one transferable-local volume,
// and a restored target attestation whose logical manifest and destination
// volume match the requested placement.
func (c *ControlPlane) validateVerifiedStorageMove(loadID, targetNodeID string, input LoadPlacementInput) error {
	handoffID := strings.TrimSpace(input.StorageHandoffID)
	targetVolumeID := strings.TrimSpace(input.TargetVolumeID)
	if handoffID == "" || targetVolumeID == "" {
		return fmt.Errorf("%w: storageHandoffId and targetVolumeId are required for a storage move", ErrCrossComputerStoragePlacement)
	}
	if _, err := uuid.Parse(targetVolumeID); err != nil {
		return fmt.Errorf("%w: targetVolumeId must be a volume UUID", ErrCrossComputerStoragePlacement)
	}
	state, found := c.store.Get(loadID)
	if !found || state.DesiredStatus != StatusStopped || state.Status != StatusStopped {
		return fmt.Errorf("%w: stop Load %s before moving its storage", ErrCrossComputerStoragePlacement, loadID)
	}
	pocketID, item, found := c.store.loadPocketItemContext(loadID)
	if !found {
		return fmt.Errorf("%w: Load %s has no Pocket storage context", ErrCrossComputerStoragePlacement, loadID)
	}
	pocket, found := c.store.GetPocketRecord(pocketID)
	if !found {
		return fmt.Errorf("%w: Pocket %s was not found", ErrCrossComputerStoragePlacement, pocketID)
	}
	storage := localStoragePlacementCores(pocketStorageCores(pocket, item.Uses.Storage))
	if len(storage) != 1 || storage[0].Class != "transferable-local" {
		return fmt.Errorf("%w: an explicit move requires exactly one transferable-local storage Core", ErrCrossComputerStoragePlacement)
	}
	pocketRuntime, err := c.store.GetPocketRuntime(pocketID)
	if err != nil {
		return err
	}
	if pocketRuntime.Desired != PocketStopped || (pocketRuntime.Status != PocketStopped && pocketRuntime.Status != PocketPlanned) {
		return fmt.Errorf("%w: stop Pocket %s before moving its storage", ErrCrossComputerStoragePlacement, pocketID)
	}
	volume, found := pocketVolumeByManifestID(pocketRuntime, storage[0].ID)
	if !found {
		return fmt.Errorf("%w: source volume %s was not found", ErrCrossComputerStoragePlacement, storage[0].ID)
	}
	if volume.Driver != "xallet-local" || volume.Scope != "host" || volume.Transfer != "snapshot" || len(volume.Attachments) != 0 {
		return fmt.Errorf("%w: source volume %s is not a stopped transferable-local volume", ErrCrossComputerStoragePlacement, volume.ManifestID)
	}
	for _, snapshot := range volume.Snapshots {
		if snapshot.ManifestID != volume.ManifestID {
			continue
		}
		for _, handoff := range snapshot.Handoffs {
			if handoff.ID != handoffID || handoff.TargetComputerNodeID != targetNodeID || handoff.Status != PocketVolumeSnapshotHandoffRestored || !handoff.ExpiresAt.After(c.now()) {
				continue
			}
			for _, attestation := range handoff.Attestations {
				if attestation.Stage == PocketVolumeSnapshotHandoffRestored && attestation.ComputerNodeID == targetNodeID && attestation.TargetVolumeID == targetVolumeID && strings.TrimSpace(attestation.Signature) != "" {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("%w: restored signed handoff %s for target Computer %s and volume %s was not found", ErrCrossComputerStoragePlacement, handoffID, targetNodeID, targetVolumeID)
}

type storagePlacementCore struct {
	ID    string
	Class string
}

func pocketStorageCores(pocket PocketRecord, attachments []PocketStorageAttachment) []storagePlacementCore {
	cores := map[string]PocketItem{}
	for _, item := range pocket.Items {
		if item.Kind == PocketItemStorage {
			cores[item.ID] = item
		}
	}
	result := make([]storagePlacementCore, 0, len(attachments))
	seen := map[string]bool{}
	for _, attachment := range attachments {
		core, found := cores[attachment.Ref]
		if !found {
			continue
		}
		class := core.Class
		if class == "" {
			class = "local-durable"
		}
		if !seen[attachment.Ref] {
			seen[attachment.Ref] = true
			result = append(result, storagePlacementCore{ID: attachment.Ref, Class: class})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func storagePlacementCoreNames(storage []storagePlacementCore) []string {
	result := make([]string, 0, len(storage))
	for _, value := range storage {
		result = append(result, value.ID+" ("+value.Class+")")
	}
	return result
}

func localStoragePlacementCores(storage []storagePlacementCore) []storagePlacementCore {
	result := make([]storagePlacementCore, 0, len(storage))
	for _, value := range storage {
		if value.Class != "external" {
			result = append(result, value)
		}
	}
	return result
}

func storageRelocationRequirement(storage []storagePlacementCore) string {
	for _, value := range storage {
		if value.Class != "transferable-local" {
			return "this local storage class is not portable; provision a new storage binding before moving it"
		}
	}
	return "an explicit snapshot hand-off through a trusted peer must complete before moving it"
}

func storagePlacementEngineAnchor(existing LoadPlacement, storage []storagePlacementCore) string {
	for _, value := range storage {
		if value.Class == "engine-local" {
			return " and OCI runtime " + string(existing.EngineID)
		}
	}
	return ""
}

// validateLocalNetworkPlacement preserves the scope of a Pocket XNI Network
// Core after first placement. The Xallet gateway's .xt names are Computer
// local today, while a native network is additionally tied to its OCI engine.
func (c *ControlPlane) validateLocalNetworkPlacement(loadID, targetNodeID string, targetEngineID EngineID, targetGuestComputerID string) error {
	pocketID, item, found := c.store.loadPocketItemContext(loadID)
	if !found || item.Uses.Network == "" {
		return nil
	}
	existing, err := c.GetLoadPlacement(loadID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	pocket, found := c.store.GetPocketRecord(pocketID)
	if !found {
		return nil
	}
	network, found := pocketNetworkCore(pocket, item.Uses.Network)
	if !found {
		return nil
	}
	anchored := existing.TargetNodeID != targetNodeID ||
		(existing.GuestComputerID != targetGuestComputerID && (existing.GuestComputerID != "" || targetGuestComputerID != ""))
	if network.Scope == "engine-local" && existing.EngineID != targetEngineID {
		anchored = true
	}
	if !anchored {
		return nil
	}
	runtimeAnchor := ""
	if network.Scope == "engine-local" {
		runtimeAnchor = " and OCI runtime " + string(existing.EngineID)
	}
	return fmt.Errorf(
		"%w: Pocket %s Item %s uses XNI network %s (%s) anchored to Computer %s%s; an entity-wide XNI tunnel must be configured before moving it",
		ErrCrossComputerNetworkPlacement,
		pocketID,
		item.ID,
		network.ID,
		network.Scope,
		existing.TargetNodeID,
		runtimeAnchor,
	)
}

type networkPlacementCore struct {
	ID    string
	Scope string
}

func pocketNetworkCore(pocket PocketRecord, id string) (networkPlacementCore, bool) {
	for _, item := range pocket.Items {
		if item.ID != id || item.Kind != PocketItemNetwork {
			continue
		}
		scope := item.Scope
		if scope == "" {
			scope = "engine-local"
		}
		return networkPlacementCore{ID: item.ID, Scope: scope}, true
	}
	return networkPlacementCore{}, false
}

func loadPlacementNodeExcluded(nodeID string, input LoadPlacementInput) bool {
	if input.ExcludeNodeID == nodeID {
		return true
	}
	for _, excluded := range input.ExcludeNodeIDs {
		if excluded == nodeID {
			return true
		}
	}
	return false
}

func (c *ControlPlane) applyLoadPlacement(value LoadPlacement) error {
	if value.LoadID == "" {
		return errors.New("load placement load ID is required")
	}
	if value.ServiceID == "" || (value.EngineID == "") == (value.PackageID == "") || value.Revision <= 0 || value.Status != LoadPlacementPlanned {
		return errors.New("load placement service, execution Package, planned status, and positive revision are required")
	}
	if value.PocketID == "" {
		value.PocketID = c.store.PocketIDForLoad(value.LoadID)
	}
	node, ok := c.store.GetNode(value.TargetNodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if value.EntityID == "" || node.EntityID != value.EntityID || !isRuntimePeer(node) {
		return errors.New("load placement target must be a host node in the entity")
	}
	return c.loadPlacementRepository().PutLoadPlacement(packagekernel.LoadPlacementRecord{
		LoadID:          value.LoadID,
		PocketID:        value.PocketID,
		ServiceID:       value.ServiceID,
		EntityID:        value.EntityID,
		TargetNodeID:    value.TargetNodeID,
		GuestComputerID: value.GuestComputerID,
		PackageID:       value.PackageID,
		EngineID:        string(value.EngineID),
		Revision:        value.Revision,
		Status:          string(value.Status),
		Reason:          value.Reason,
		CreatedAt:       value.CreatedAt,
		UpdatedAt:       value.UpdatedAt,
	})
}

func (c *ControlPlane) GetLoadPlacement(loadID string) (LoadPlacement, error) {
	record, err := c.loadPlacementRepository().GetLoadPlacement(loadID)
	if err != nil {
		return LoadPlacement{}, err
	}
	return loadPlacementFromRecord(record), nil
}

func (c *ControlPlane) ListLoadPlacements() ([]LoadPlacement, error) {
	records, err := c.loadPlacementRepository().ListLoadPlacements()
	if err != nil {
		return nil, err
	}
	values := make([]LoadPlacement, 0, len(records))
	for _, record := range records {
		values = append(values, loadPlacementFromRecord(record))
	}
	return values, nil
}

func loadPlacementFromRecord(record packagekernel.LoadPlacementRecord) LoadPlacement {
	return LoadPlacement{
		LoadID:          record.LoadID,
		PocketID:        record.PocketID,
		ServiceID:       record.ServiceID,
		EntityID:        record.EntityID,
		TargetNodeID:    record.TargetNodeID,
		GuestComputerID: record.GuestComputerID,
		PackageID:       record.PackageID,
		EngineID:        EngineID(record.EngineID),
		Revision:        record.Revision,
		Status:          LoadPlacementStatus(record.Status),
		Reason:          record.Reason,
		CreatedAt:       record.CreatedAt,
		UpdatedAt:       record.UpdatedAt,
	}
}

func (s *Server) handleLoadPlacement(w http.ResponseWriter, r *http.Request, load Manifest) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		value, err := control.GetLoadPlacement(load.ID)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	case http.MethodPut:
		var input LoadPlacementInput
		if !decodeBody(w, r, &input) {
			return
		}
		driver, err := s.supervisor.driverFor(load)
		if err != nil || !placementDriverSupported(driver) {
			http.Error(w, "load does not have a placeable execution Package", http.StatusUnprocessableEntity)
			return
		}
		value, err := control.PlanLoadPlacement(load, driver, input)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, http.StatusOK)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleLoadPlacementCandidates(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	driver, err := s.supervisor.driverFor(load)
	if err != nil || !placementDriverSupported(driver) {
		http.Error(w, "load does not have a placeable execution Package", http.StatusUnprocessableEntity)
		return
	}
	assessment, err := control.AssessLoadPlacement(load, driver, LoadPlacementInput{PreferredNodeID: strings.TrimSpace(r.URL.Query().Get("preferredNodeId"))})
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, assessment, http.StatusOK)
}

func (s *Server) handleLoadObservations(w http.ResponseWriter, r *http.Request, load Manifest) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	values, err := control.ListLoadObservations(load.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, map[string]any{"observations": values}, http.StatusOK)
}

func (s *Server) handleLoadFailover(w http.ResponseWriter, r *http.Request, load Manifest) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodGet {
		assessment, err := control.AssessLoadFailover(load.ID)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, assessment, http.StatusOK)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		GrantID    string `json:"grantId,omitempty"`
		ApprovalID string `json:"approvalId,omitempty"`
	}
	if r.ContentLength != 0 && !decodeBody(w, r, &input) {
		return
	}
	current, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		routingError(w, err)
		return
	}
	if err := control.ValidateLoadFailover(current); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	driver, err := s.supervisor.driverFor(load)
	if err != nil || driver.Kind != DriverOCI {
		http.Error(w, "load does not have an OCI runtime definition", http.StatusUnprocessableEntity)
		return
	}
	replacement, err := control.PlanLoadPlacement(
		load, driver, LoadPlacementInput{ExcludeNodeID: current.TargetNodeID},
	)
	if err != nil {
		routingError(w, err)
		return
	}
	control.audit(current.EntityID, "LOAD_FAILOVER_PLANNED", load.ID, map[string]any{
		"previousNodeId": current.TargetNodeID,
		"targetNodeId":   replacement.TargetNodeID,
		"revision":       replacement.Revision,
	})
	state, _ := s.store.Get(load.ID)
	result := LoadFailoverResult{Placement: replacement, DesiredStatus: state.DesiredStatus}
	if state.DesiredStatus != StatusRunning {
		writeJSON(w, result, http.StatusOK)
		return
	}

	approval, authorized, err := control.AuthorizePocketAction(
		load, replacement, "start", input.GrantID, input.ApprovalID,
	)
	if err != nil {
		// Planning is intentionally preserved: it is a safe, auditable recovery
		// decision. Starting off-device stays an explicit authorized action.
		result.BlockedReason = err.Error()
		control.audit(current.EntityID, "LOAD_FAILOVER_RESTORE_BLOCKED", load.ID, map[string]any{
			"targetNodeId": replacement.TargetNodeID, "revision": replacement.Revision,
			"reason": result.BlockedReason,
		})
		writeJSON(w, result, http.StatusAccepted)
		return
	}
	if approval.ID != "" {
		result.Approval = &approval
	}
	if !authorized {
		writeJSON(w, result, http.StatusAccepted)
		return
	}
	command, err := s.dispatchRemoteLoadCommand(r.Context(), control, load.ID, StatusRunning, approval.ID)
	if err != nil {
		result.BlockedReason = err.Error()
		control.audit(current.EntityID, "LOAD_FAILOVER_RESTORE_BLOCKED", load.ID, map[string]any{
			"targetNodeId": replacement.TargetNodeID, "revision": replacement.Revision,
			"reason": result.BlockedReason,
		})
		writeJSON(w, result, http.StatusAccepted)
		return
	}
	result.Command = &command
	control.audit(current.EntityID, "LOAD_FAILOVER_RESTORE_DISPATCHED", load.ID, map[string]any{
		"targetNodeId": replacement.TargetNodeID, "revision": replacement.Revision,
		"commandId": command.ID,
	})
	writeJSON(w, result, http.StatusAccepted)
}
