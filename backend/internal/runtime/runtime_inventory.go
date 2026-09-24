package runtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"sort"
	"strings"
	"time"

	packagekernel "github.com/akive/xallet/backend/kernel"
	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
)

const defaultComputerInventoryObservationTimeout = 8 * time.Second

// PublishLocalRuntimeInventory keeps the convenient local call surface while
// ensuring every Computer observation has a bounded deadline. Callers that
// already own an operation context should use PublishLocalRuntimeInventoryContext.
func (c *ControlPlane) PublishLocalRuntimeInventory(engines []EngineInventory) (HostRuntimeInventory, error) {
	return c.PublishLocalRuntimeInventoryContext(context.Background(), engines)
}

func computerInventoryObservationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, defaultComputerInventoryObservationTimeout)
}

// PublishLocalRuntimeInventoryContext refreshes the public, privacy-safe
// Computer record. Tool, package, display, and process discovery all share
// this one deadline so a blocked local command cannot stall reconciliation.
func (c *ControlPlane) PublishLocalRuntimeInventoryContext(ctx context.Context, engines []EngineInventory) (HostRuntimeInventory, error) {
	ctx, cancel := computerInventoryObservationContext(ctx)
	defer cancel()

	// Observer Packages are persistent JSON-lines processes. Keep one complete
	// inventory request in flight at a time so periodic reconciliation, an
	// explicit client refresh, and startup discovery cannot interleave requests
	// on the same Package IPC stream.
	select {
	case c.inventoryObservation <- struct{}{}:
		defer func() { <-c.inventoryObservation }()
	case <-ctx.Done():
		return HostRuntimeInventory{}, fmt.Errorf("wait for current Computer observation: %w", ctx.Err())
	}
	entity, entityErr := c.GetEntity()
	owned := entityErr == nil
	if entityErr != nil && !errors.Is(entityErr, ErrControlPlaneNotConfigured) {
		return HostRuntimeInventory{}, entityErr
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	observedAt := c.now()
	previous, previousErr := c.GetHostRuntimeInventory(identity.NodeID)
	observationWarnings := []string{}
	serviceCandidates := c.builderServiceCandidates()
	packages := []HostRuntimePackage(nil)
	if observer := c.builderPackageObserverSnapshot(); observer != nil {
		// A standalone Builder Package is authoritative when it is available.
		// The local probe remains a development-only fallback when that Package
		// has not been installed yet.
		if observedPackages, observeErr := observer(ctx, observedAt, serviceCandidates); observeErr == nil {
			packages = observedPackages
		} else if c.builderPackageFallbackEnabled() {
			packages = discoverComputerToolchainPackages(ctx, observedAt)
			packages = append(packages, discoverServiceBuilderPackages(ctx, serviceCandidates, observedAt)...)
		} else {
			observationWarnings = append(observationWarnings, "builder observer unavailable")
		}
	} else if c.builderPackageFallbackEnabled() {
		packages = discoverComputerToolchainPackages(ctx, observedAt)
		packages = append(packages, discoverServiceBuilderPackages(ctx, serviceCandidates, observedAt)...)
	}
	previousHealth := ComputerHealth{}
	if previousErr == nil {
		previousHealth = previous.Computer.Health
	}
	capabilities := []string{"runtime.oci"}
	for _, pkg := range packages {
		capabilities = append(capabilities, pkg.Capabilities...)
	}
	displayProbe := HostRuntimeDisplay{Platform: runtime.GOOS}
	if observer := c.displayPackageObserverSnapshot(); observer != nil {
		if observed, observeErr := observer(ctx, observedAt); observeErr == nil {
			displayProbe = observed
		} else if c.displayPackageFallbackEnabled() {
			displayProbe = probeHostRuntimeDisplayContext(ctx)
		} else {
			observationWarnings = append(observationWarnings, "display observer unavailable")
		}
	} else if c.displayPackageFallbackEnabled() {
		displayProbe = probeHostRuntimeDisplayContext(ctx)
	}
	capabilities = append(capabilities, displayProbe.NodeCapabilities()...)
	nodeKind := NodeKindHost
	peerRole := PeerRoleMain
	parentNodeID := ""
	placement := NodePlacementDevice
	platform := runtime.GOOS
	syncCursor := ""
	for _, engine := range engines {
		if engine.Available {
			capabilities = append(capabilities, "runtime.oci."+string(engine.EngineID))
		}
	}
	if existing, ok := c.store.GetNode(identity.NodeID); ok {
		if !owned || existing.EntityID != entity.ID {
			return HostRuntimeInventory{}, errors.New("local node belongs to another entity")
		}
		capabilities = append(capabilities, existing.Capabilities...)
		nodeKind = existing.NodeKind
		peerRole = existing.PeerRole
		parentNodeID = existing.ParentNodeID
		placement = existing.Placement
		if existing.Platform != "" {
			platform = existing.Platform
		}
		syncCursor = existing.SyncCursor
	}
	if owned {
		if err := c.verifyLocalEntityPeerAuthority(entity, identity); err != nil {
			return HostRuntimeInventory{}, err
		}
		if _, err := c.store.UpsertNode(NodeRecordInput{
			NodeID:       identity.NodeID,
			EntityID:     entity.ID,
			NodeKind:     nodeKind,
			PeerRole:     peerRole,
			ParentNodeID: parentNodeID,
			Placement:    placement,
			Platform:     platform,
			Capabilities: uniqueSortedStrings(capabilities),
			PublicKey:    identity.PublicKey,
			TrustLevel:   NodeTrustTrusted,
			SyncCursor:   syncCursor,
		}); err != nil {
			return HostRuntimeInventory{}, err
		}
	}
	computer := Computer{Schema: computerSchema, Platform: runtime.GOOS, ObservedAt: observedAt}
	if observer := c.computerPackageObserverSnapshot(); observer != nil {
		if observed, observeErr := observer(ctx, observedAt); observeErr == nil {
			computer = observed
		} else if c.computerPackageFallbackEnabled() {
			computer = probeComputer(observedAt)
		} else {
			observationWarnings = append(observationWarnings, "Computer observer unavailable")
		}
	} else if c.computerPackageFallbackEnabled() {
		computer = probeComputer(observedAt)
	}
	processObservation := ComputerProcessObservation{Status: "unsupported", ObservedAt: observedAt}
	if observer := c.computerProcessPackageObserverSnapshot(); observer != nil {
		if observed, observeErr := observer(ctx, observedAt); observeErr == nil {
			processObservation = observed
		} else if c.computerProcessPackageFallbackEnabled() {
			processObservation = observeComputerProcesses(ctx)
		} else {
			observationWarnings = append(observationWarnings, "process observer unavailable")
		}
	} else if c.computerProcessPackageFallbackEnabled() {
		processObservation = observeComputerProcesses(ctx)
	}
	computer.Processes = processObservation
	value := HostRuntimeInventory{
		Schema:       "xallet.runtime.inventory.v1",
		NodeID:       identity.NodeID,
		EntityID:     entity.ID,
		Computer:     computer,
		Engines:      cloneEngineInventories(engines),
		Packages:     packages,
		DisplayProbe: displayProbe,
		ObservedAt:   observedAt,
	}
	var packageRelations []HostRuntimeRelation
	var installerPackages []HostRuntimePackage
	var installations []HostRuntimeInstallation
	var installerRelations []HostRuntimeRelation
	if observer := c.installerPackageObserverSnapshot(); observer != nil {
		var observeErr error
		installerPackages, installations, installerRelations, observeErr = observer(ctx, observedAt)
		if observeErr != nil && c.installerPackageFallbackEnabled() {
			installerPackages, installations, installerRelations = discoverPackageManagers(ctx)
		} else if observeErr != nil {
			observationWarnings = append(observationWarnings, "installer observer unavailable")
		}
	} else if c.installerPackageFallbackEnabled() {
		installerPackages, installations, installerRelations = discoverPackageManagers(ctx)
	}
	value.Installations = installations
	value.Packages = append(value.Packages, installerPackages...)
	// Package observations are entirely composition-owned. There is no
	// kernel-side software-family catalog or fallback: when the generic Package
	// Observer is not selected, that part of the Computer graph is not observed.
	observedPackages := []HostRuntimePackage(nil)
	observedRelations := []HostRuntimeRelation(nil)
	if observer := c.packageObserverSnapshot(); observer != nil {
		if packagesFound, relationsFound, observeErr := observer(ctx, observedAt); observeErr == nil {
			observedPackages = packagesFound
			observedRelations = append(observedRelations, relationsFound...)
		} else {
			observationWarnings = append(observationWarnings, "Package observer unavailable")
		}
	}
	value.Packages = append(value.Packages, observedPackages...)
	if observer := c.packetPackageObserverSnapshot(); observer != nil {
		if packetPackages, packets, packetRelations, observeErr := observer(ctx, observedAt); observeErr == nil {
			value.Packages = append(value.Packages, packetPackages...)
			value.Packets = mergeRuntimePackets(packets)
			value.Relations = append(value.Relations, packetRelations...)
		} else {
			observationWarnings = append(observationWarnings, "Packet observer unavailable")
		}
	}
	value.Packages = append(value.Packages, displayRuntimeOrganizers(displayProbe, observedAt)...)
	ociPackages := []HostRuntimePackage(nil)
	if observer := c.ociPackageObserverSnapshot(); observer != nil {
		if observedPackages, observeErr := observer(ctx, observedAt); observeErr == nil {
			ociPackages = observedPackages
		} else if c.ociPackageFallbackEnabled() {
			ociPackages = computerOCIPackages(engines, observedAt)
		} else {
			observationWarnings = append(observationWarnings, "Container observer unavailable")
		}
	} else if c.ociPackageFallbackEnabled() {
		ociPackages = computerOCIPackages(engines, observedAt)
	} else {
		// A selected OCI Manager may provide engine observations without the
		// optional legacy OCI observer Package. Materialize those typed facts
		// into the Computer graph instead of requiring a second Package.
		ociPackages = computerOCIPackages(engines, observedAt)
	}
	value.Packages = append(value.Packages, ociPackages...)
	virtualizerPackages := []HostRuntimePackage(nil)
	virtualizerRelations := []HostRuntimeRelation(nil)
	if observer := c.virtualizerPackageObserverSnapshot(); observer != nil {
		var observeErr error
		virtualizerPackages, virtualizerRelations, observeErr = observer(ctx, observedAt)
		if observeErr != nil && c.virtualizerPackageFallbackEnabled() {
			virtualizerPackages, virtualizerRelations = computerVirtualizerPackages(ctx, observedAt)
		} else if observeErr != nil {
			observationWarnings = append(observationWarnings, "virtualizer observer unavailable")
		}
	} else if c.virtualizerPackageFallbackEnabled() {
		virtualizerPackages, virtualizerRelations = computerVirtualizerPackages(ctx, observedAt)
	}
	value.Packages = append(value.Packages, virtualizerPackages...)
	localPackages, localWorkers, localRelations := observeLocalRuntimeWorkers(c.store, identity.NodeID, observedAt)
	value.Packages = append(value.Packages, localPackages...)
	value.Workers = append(value.Workers, localWorkers...)
	value.Relations = append(value.Relations, installerRelations...)
	value.Relations = append(value.Relations, observedRelations...)
	value.Relations = append(value.Relations, virtualizerRelations...)
	value.Relations = append(value.Relations, localRelations...)
	// The active composition is part of this Computer's software graph. It is
	// added before package merging so selected Packages can participate in the
	// same graph validation and later capability placement as observed Packages.
	value.Packages = append(value.Packages, c.activeCompositionPackageObservations(observedAt)...)
	value.Packages, packageRelations = linkToolchainPackages(value.Packages, value.Installations, observedAt)
	value.Relations = append(value.Relations, packageRelations...)
	value.Packages = mergeRuntimePackages(value.Packages)
	value.Relations = append(value.Relations, localRuntimePackageRelations(value.Packages, observedAt)...)
	value.Relations = append(value.Relations, workerBuilderPackageRelations(value.Packages, value.Workers, observedAt)...)
	value.Relations = mergeRuntimeRelations(value.Relations)
	value.Computer.ObservationWarnings = uniqueSortedStrings(observationWarnings)
	if previousErr == nil {
		value.Computer.LinkContexts = append([]ComputerLinkContext(nil), previous.Computer.LinkContexts...)
		value.Computer.GuestComputers = cloneComputerGuests(previous.Computer.GuestComputers)
		value.Relations = append(value.Relations, guestComputerRelations(previous.Relations)...)
	}
	c.syncComputerInventory(&value)
	if err := c.applyHostRuntimeInventory(value); err != nil {
		return HostRuntimeInventory{}, err
	}
	ownership := "unowned"
	if owned {
		ownership = "owned"
	}
	c.audit(entity.ID, "HOST_RUNTIME_INVENTORY_UPDATED", identity.NodeID, map[string]any{"engineCount": len(engines), "ownership": ownership})
	c.recordComputerHealthTransition(entity.ID, identity.NodeID, previousHealth, value.Computer.Health)
	if owned {
		c.control("HOST_RUNTIME_INVENTORY_UPDATED", entity.ID, map[string]any{"nodeId": identity.NodeID})
	}
	return cloneHostRuntimeInventory(value), nil
}

func (c *ControlPlane) verifyLocalEntityPeerAuthority(entity Entity, identity LocalNodeIdentityView) error {
	seed, err := c.profileRepository().GetEntitySeed(entity.ID)
	if errors.Is(err, sql.ErrNoRows) {
		// Legacy and explicit low-level test Entities predate seed ownership.
		return nil
	}
	if err != nil {
		return fmt.Errorf("load Entity authority: %w", err)
	}
	if seed.Coordinator == nil {
		return errors.New("seed-owned Entity is missing its coordinator authority binding")
	}
	binding := *seed.Coordinator
	if binding.EntityID != entity.ID || binding.PeerID != identity.NodeID ||
		binding.PublicKey != identity.PublicKey || entity.CoordinatorNodeID != binding.PeerID {
		return errors.New("local Main peer does not match the Entity coordinator authority binding")
	}
	if err := verifyEntityPeerAuthority(binding, seed.EntityPublicKey); err != nil {
		return fmt.Errorf("verify Entity coordinator authority: %w", err)
	}
	return nil
}

func (c *ControlPlane) recordComputerHealthTransition(entityID, nodeID string, previous, current ComputerHealth) {
	if previous.Status == "" || (previous.Status == current.Status &&
		previous.PlacementReady == current.PlacementReady &&
		previous.ResourcePressureKnown == current.ResourcePressureKnown &&
		previous.ResourcePressureReason == current.ResourcePressureReason) {
		return
	}
	c.audit(entityID, "COMPUTER_HEALTH_CHANGED", nodeID, map[string]any{
		"previousStatus":         previous.Status,
		"status":                 current.Status,
		"previousPlacementReady": previous.PlacementReady,
		"placementReady":         current.PlacementReady,
		"resourcePressureKnown":  current.ResourcePressureKnown,
		"resourcePressureReason": current.ResourcePressureReason,
		"placementReasons":       append([]string(nil), current.PlacementReasons...),
		"reasons":                append([]string(nil), current.Reasons...),
		"observedAt":             current.ObservedAt,
	})
	if entityID != "" {
		c.control("COMPUTER_HEALTH_CHANGED", entityID, map[string]any{
			"nodeId": nodeID, "previousStatus": previous.Status, "status": current.Status,
			"previousPlacementReady": previous.PlacementReady, "placementReady": current.PlacementReady,
			"resourcePressureKnown": current.ResourcePressureKnown, "resourcePressureReason": current.ResourcePressureReason,
		})
	}
}

func (c *ControlPlane) builderServiceCandidates() []builderprotocol.Candidate {
	if c == nil || c.store == nil {
		return nil
	}
	candidates := make([]builderprotocol.Candidate, 0)
	for _, service := range c.store.catalog.List() {
		capabilities := runtimeAndBuildCapabilities(service.Capabilities)
		if len(capabilities) == 0 {
			continue
		}
		target, supported := service.Hosts[c.store.host]
		if !supported || !target.Enabled || target.Driver == nil ||
			(target.Driver.Kind != DriverScriptedLoad && target.Driver.Kind != DriverPackageInstall) {
			continue
		}
		commands := append([]string{}, target.Driver.Binaries...)
		if binary := strings.TrimSpace(target.Driver.Binary); binary != "" {
			commands = append([]string{binary}, commands...)
		}
		commands = uniqueStringsInOrder(commands)
		if len(commands) == 0 {
			continue
		}
		serviceID := strings.TrimSpace(service.ServiceID)
		if serviceID == "" {
			continue
		}
		name := strings.TrimSpace(service.Name)
		if name == "" {
			name = serviceID
		}
		candidates = append(candidates, builderprotocol.Candidate{
			ID: serviceID, PackageID: "package:service/" + serviceID, Name: name, Kind: "service",
			Commands: commands, VersionArgs: []string{"--version"}, Capabilities: capabilities,
		})
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ID < candidates[j].ID })
	return candidates
}

func uniqueStringsInOrder(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

// RefreshObservedComputerHealth lets the entity coordinator materialize the
// passage of time in replicated Computer inventory. Inventory freshness is not
// merely a read-time presentation detail: when a peer stops reporting, the
// coordinator persists the resulting stale state, audits it, and replicates it
// to the other trusted hosts. A sole host may perform the same maintenance;
// with several hosts and no coordinator, nobody guesses leadership.
func (c *ControlPlane) RefreshObservedComputerHealth() error {
	entity, err := c.GetEntity()
	if err != nil {
		return err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	if !c.ownsComputerHealthMonitoring(entity, identity.NodeID) {
		return nil
	}
	inventories, err := c.ListHostRuntimeInventories()
	if err != nil {
		return err
	}
	for _, inventory := range inventories {
		if inventory.EntityID != entity.ID {
			continue
		}
		previous, previousErr := c.persistedComputerHealth(inventory.NodeID)
		if previousErr != nil {
			return previousErr
		}
		current := inventory.Computer.Health
		staleContexts := markStaleLinkContexts(&inventory, c.now())
		if computerHealthEquivalent(previous, current) && len(staleContexts) == 0 {
			continue
		}
		if err := c.applyHostRuntimeInventory(inventory); err != nil {
			return err
		}
		c.recordComputerHealthTransition(entity.ID, inventory.NodeID, previous, current)
		for _, contextID := range staleContexts {
			c.audit(entity.ID, "LINK_CONTEXT_STALE", contextID, nil)
		}
		c.control("HOST_RUNTIME_INVENTORY_UPDATED", entity.ID, map[string]any{"nodeId": inventory.NodeID})
	}
	return nil
}

func (c *ControlPlane) ownsComputerHealthMonitoring(entity Entity, localNodeID string) bool {
	if entity.CoordinatorNodeID != "" {
		return entity.CoordinatorNodeID == localNodeID
	}
	hostCount := 0
	for _, node := range c.store.ListNodes() {
		if node.EntityID == entity.ID && isRuntimePeer(node) && (node.TrustLevel == NodeTrustPaired || node.TrustLevel == NodeTrustTrusted) {
			hostCount++
		}
	}
	return hostCount <= 1
}

func (c *ControlPlane) persistedComputerHealth(nodeID string) (ComputerHealth, error) {
	record, err := c.computerInventoryRepository().GetComputerInventory(nodeID)
	if err != nil {
		return ComputerHealth{}, err
	}
	var computer Computer
	var inventory HostRuntimeInventory
	if err := json.Unmarshal(record.Payload, &inventory); err != nil {
		return ComputerHealth{}, err
	}
	computer = inventory.Computer
	return computer.Health, nil
}

func computerHealthEquivalent(left, right ComputerHealth) bool {
	if left.Status != right.Status || left.InventoryFresh != right.InventoryFresh ||
		left.AvailableRuntimeCount != right.AvailableRuntimeCount ||
		left.ReadyRuntimeCount != right.ReadyRuntimeCount ||
		left.PlacementReady != right.PlacementReady ||
		left.ObservedContainerCount != right.ObservedContainerCount ||
		left.ManagedContainerCount != right.ManagedContainerCount ||
		left.ExternalContainerCount != right.ExternalContainerCount ||
		left.ManagedNetworkCount != right.ManagedNetworkCount ||
		left.ExternalNetworkCount != right.ExternalNetworkCount ||
		left.ManagedVolumeCount != right.ManagedVolumeCount ||
		left.ExternalVolumeCount != right.ExternalVolumeCount ||
		left.UnhealthyContainerCount != right.UnhealthyContainerCount ||
		left.ExternalUnhealthyContainerCount != right.ExternalUnhealthyContainerCount ||
		left.ManagedCPUPercent != right.ManagedCPUPercent ||
		left.ManagedMemoryBytes != right.ManagedMemoryBytes ||
		left.ManagedCPUMetricsObserved != right.ManagedCPUMetricsObserved ||
		left.ManagedMemoryMetricsObserved != right.ManagedMemoryMetricsObserved ||
		left.ExternalCPUPercent != right.ExternalCPUPercent ||
		left.ExternalMemoryBytes != right.ExternalMemoryBytes ||
		left.ExternalCPUMetricsObserved != right.ExternalCPUMetricsObserved ||
		left.ExternalMemoryMetricsObserved != right.ExternalMemoryMetricsObserved ||
		left.ResourcePressureKnown != right.ResourcePressureKnown ||
		left.ResourcePressureReason != right.ResourcePressureReason ||
		!left.ObservedAt.Equal(right.ObservedAt) || len(left.Reasons) != len(right.Reasons) ||
		len(left.PlacementReasons) != len(right.PlacementReasons) {
		return false
	}
	for index := range left.Reasons {
		if left.Reasons[index] != right.Reasons[index] {
			return false
		}
	}
	for index := range left.PlacementReasons {
		if left.PlacementReasons[index] != right.PlacementReasons[index] {
			return false
		}
	}
	return true
}

func (c *ControlPlane) applyHostRuntimeInventory(value HostRuntimeInventory) error {
	normalizeRuntimeObservationProvenance(&value)
	if value.EntityID == "" {
		identity, err := c.store.LocalIdentity()
		if err != nil {
			return err
		}
		if value.NodeID != identity.NodeID {
			return errors.New("unowned runtime inventory must describe the local Computer")
		}
		if _, err := c.GetEntity(); !errors.Is(err, ErrControlPlaneNotConfigured) {
			if err != nil {
				return err
			}
			return errors.New("owned runtime inventory must identify its Entity")
		}
		if _, exists := c.store.GetNode(value.NodeID); exists {
			return errors.New("unowned runtime inventory cannot use an Entity Node membership")
		}
	} else {
		node, ok := c.store.GetNode(value.NodeID)
		if !ok {
			return ErrNodeNotFound
		}
		if node.EntityID != value.EntityID || !isRuntimePeer(node) {
			return errors.New("runtime inventory must belong to a host node in the entity")
		}
	}
	if err := c.filterRuntimeObservation(&value); err != nil {
		return err
	}
	if err := validateContainerOwnership(value.Containers); err != nil {
		return err
	}
	if err := validateRuntimeComputerGraph(value); err != nil {
		return err
	}
	c.syncComputerInventory(&value)
	// HostRuntimeWorker may carry a local supervisor PID while it is in
	// memory. The durable inventory is shared with Nodes and API clients, so
	// keep only the privacy-safe Worker projection at the persistence boundary.
	value.Workers = cloneComputerWorkers(value.Workers)
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.computerInventoryRepository().PutComputerInventory(packagekernel.ComputerInventoryRecord{
		NodeID: value.NodeID, EntityID: value.EntityID, Payload: payload, ObservedAt: value.ObservedAt,
	})
}

// validateContainerOwnership makes the ownership boundary explicit in the
// development model. A Computer may observe any OCI container, but a
// container must declare whether it is Xallet-managed or externally observed;
// source is provenance, not an implicit ownership fallback.
func validateContainerOwnership(containers []HostRuntimeContainer) error {
	for _, container := range containers {
		if container.ID == "" || container.ManagerPackageID == "" {
			return errors.New("Container observation requires its identity and Manager Package")
		}
		switch container.Ownership {
		case "managed":
		case "observed":
		default:
			return errors.New("Container observation ownership must be managed or observed")
		}
	}
	return nil
}

func validateRuntimeComputerGraph(inventory HostRuntimeInventory) error {
	normalizeRuntimeObservationProvenance(&inventory)
	packages := map[string]HostRuntimePackage{}
	for _, pkg := range inventory.Packages {
		if pkg.ID == "" || len(pkg.Roles) == 0 {
			return errors.New("every observed software unit must be a Package with one or more roles")
		}
		packages[pkg.ID] = pkg
	}
	containers := map[string]bool{}
	for _, container := range inventory.Containers {
		manager, found := packages[container.ManagerPackageID]
		if !found || !packageHasRole(manager, PackageRoleManager) {
			return fmt.Errorf("Container %s must be managed by a Manager Package", container.ID)
		}
		containers[container.ID] = true
	}
	workers := map[string]bool{}
	for _, worker := range inventory.Workers {
		pkg, found := packages[worker.PackageID]
		if !found || !packageHasRole(pkg, PackageRoleWorker) {
			return fmt.Errorf("Worker %s must represent an active Worker Package", worker.ID)
		}
		if worker.ContainerID != "" && !containers[worker.ContainerID] {
			return fmt.Errorf("Worker %s references an unknown Container", worker.ID)
		}
		workers[worker.ID] = true
	}
	packets := map[string]bool{}
	for _, packet := range inventory.Packets {
		if packet.ID == "" || !packet.Kind.Valid() || strings.TrimSpace(packet.Status) == "" {
			return errors.New("every observed Packet requires an identity, kind, and status")
		}
		if packets[packet.ID] {
			return fmt.Errorf("Computer graph contains duplicate Packet %s", packet.ID)
		}
		packets[packet.ID] = true
	}
	installations := map[string]bool{}
	for _, installation := range inventory.Installations {
		if installation.ID == "" || installation.PackageID == "" {
			return errors.New("installation observation requires its identity and managing Package")
		}
		if _, found := packages[installation.PackageID]; !found {
			return fmt.Errorf("installation %s references an unknown managing Package", installation.ID)
		}
		installations[installation.ID] = true
	}
	guestComputers := map[string]bool{}
	for _, guest := range inventory.Computer.GuestComputers {
		if guest.ID != "" {
			guestComputers[guest.ID] = true
		}
	}
	for _, relation := range inventory.Relations {
		if relation.From == "" || relation.To == "" || relation.Kind == "" {
			return errors.New("Computer relation requires from, to, and kind")
		}
		_, fromPackage := packages[relation.From]
		_, toPackage := packages[relation.To]
		fromKnown := fromPackage || containers[relation.From] || workers[relation.From] || packets[relation.From] || installations[relation.From] || guestComputers[relation.From]
		toKnown := toPackage || containers[relation.To] || workers[relation.To] || packets[relation.To] || installations[relation.To] || guestComputers[relation.To]
		if !fromKnown || !toKnown {
			return fmt.Errorf("Computer relation %s points outside the observed graph", relation.Kind)
		}
		switch relation.Kind {
		case packageRelationProvides:
			if (!fromPackage && !installations[relation.From]) || (!toPackage && !installations[relation.To]) {
				return errors.New("provides must connect Packages or installation observations")
			}
		case packageRelationRequires:
			if !fromPackage || !toPackage {
				return errors.New("requires must relate one Package to another Package")
			}
		case packageRelationHosts:
			if !fromPackage || !toPackage {
				return errors.New("hosts must relate one Package to another Package")
			}
			from := packages[relation.From]
			to := packages[relation.To]
			validOrganizerManager := packageHasRole(from, PackageRoleOrganizer) && packageHasRole(to, PackageRoleManager)
			validManagerBuilder := packageHasRole(from, PackageRoleManager) && packageHasRole(to, PackageRoleBuilder)
			validBuilderWorker := packageHasRole(from, PackageRoleBuilder) && packageHasRole(to, PackageRoleWorker)
			if !validOrganizerManager && !validManagerBuilder && !validBuilderWorker {
				return errors.New("hosts must connect an Organizer to a Manager, a Manager to a Builder, or a Builder to a Worker Package")
			}
		case packageRelationCreates:
			if !fromPackage {
				return errors.New("creates must originate from a Package")
			}
			if containers[relation.To] {
				if !packageHasRole(packages[relation.From], PackageRoleManager) {
					return errors.New("creates must use a Manager Package to create a Container")
				}
			} else if workers[relation.To] {
				if !packageHasRole(packages[relation.From], PackageRoleWorker) && !packageHasRole(packages[relation.From], PackageRoleManager) && !packageHasRole(packages[relation.From], PackageRoleOrganizer) {
					return errors.New("creates must use an execution Package to create a Worker")
				}
			} else if guestComputers[relation.To] {
				if !packageHasRole(packages[relation.From], PackageRoleOrganizer) {
					return errors.New("creates must use an Organizer Package to create a guest Computer")
				}
			} else {
				return errors.New("creates must target a Container, Worker, or guest Computer")
			}
		case packageRelationContains:
			if !containers[relation.From] || !workers[relation.To] {
				return errors.New("contains must relate a Container to a Worker")
			}
		case packageRelationObserves:
			if !fromPackage || !toKnown {
				return errors.New("observes must originate from a Package and target a known graph object")
			}
			if packets[relation.To] && !packageHasRole(packages[relation.From], PackageRoleOrganizer) {
				return errors.New("only an Organizer Package can observe a Packet")
			}
		case packageRelationUses:
			if (!fromPackage && !workers[relation.From] && !containers[relation.From]) || !toKnown {
				return errors.New("uses must originate from a Package or Pack and target a known graph object")
			}
		default:
			return fmt.Errorf("unsupported Package relationship %q", relation.Kind)
		}
	}
	if err := validateKernelComputerGraph(inventory); err != nil {
		return fmt.Errorf("kernel Computer graph: %w", err)
	}
	return nil
}

func runtimeAndBuildCapabilities(capabilities []string) []string {
	requirements, err := builderRequirementsForCapabilities(capabilities)
	if err != nil {
		return nil
	}
	provided := make([]string, 0, len(requirements))
	for _, requirement := range requirements {
		provided = append(provided, requirement.Capability)
	}
	return uniqueSortedStrings(provided)
}

func (c *ControlPlane) GetHostRuntimeInventory(nodeID string) (HostRuntimeInventory, error) {
	record, err := c.computerInventoryRepository().GetComputerInventory(nodeID)
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	var value HostRuntimeInventory
	if err := json.Unmarshal(record.Payload, &value); err != nil {
		return HostRuntimeInventory{}, err
	}
	value.NodeID, value.EntityID, value.ObservedAt = record.NodeID, record.EntityID, record.ObservedAt
	if err := validateContainerOwnership(value.Containers); err != nil {
		return HostRuntimeInventory{}, err
	}
	if value.Schema == "" {
		value.Schema = "xallet.runtime.inventory.v1"
	}
	c.syncComputerInventory(&value)
	return value, nil
}

func (c *ControlPlane) ListHostRuntimeInventories() ([]HostRuntimeInventory, error) {
	records, err := c.computerInventoryRepository().ListComputerInventories()
	if err != nil {
		return nil, err
	}
	values := []HostRuntimeInventory{}
	for _, record := range records {
		var value HostRuntimeInventory
		if err := json.Unmarshal(record.Payload, &value); err != nil {
			return nil, err
		}
		value.NodeID, value.EntityID, value.ObservedAt = record.NodeID, record.EntityID, record.ObservedAt
		if err := validateContainerOwnership(value.Containers); err != nil {
			return nil, err
		}
		if value.Schema == "" {
			value.Schema = "xallet.runtime.inventory.v1"
		}
		c.syncComputerInventory(&value)
		values = append(values, value)
	}
	return values, nil
}

// ListComputerMonitorEntries returns the compact operator view for every owned
// host Computer. Before ownership is established it returns only the local
// provisionally observed Computer; that observation is not a Node membership.
// An owned host without inventory is intentionally kept in the result so
// unknown health cannot be mistaken for a Computer that disappeared.
func (c *ControlPlane) ListComputerMonitorEntries() ([]ComputerMonitorEntry, error) {
	inventories, err := c.ListHostRuntimeInventories()
	if err != nil {
		return nil, err
	}
	entity, entityErr := c.GetEntity()
	if errors.Is(entityErr, ErrControlPlaneNotConfigured) {
		identity, identityErr := c.store.LocalIdentity()
		if identityErr != nil {
			return nil, identityErr
		}
		for _, inventory := range inventories {
			if inventory.NodeID != identity.NodeID || inventory.EntityID != "" {
				continue
			}
			entry := ComputerMonitorEntry{
				NodeID: identity.NodeID, Platform: inventory.Computer.Platform,
				Ownership: "unowned", Placement: NodePlacementDevice,
				LastSeen: inventory.ObservedAt,
			}
			populateComputerMonitorInventory(&entry, inventory)
			return []ComputerMonitorEntry{entry}, nil
		}
		return []ComputerMonitorEntry{}, nil
	}
	if entityErr != nil {
		return nil, entityErr
	}
	placements, err := c.ListLoadPlacements()
	if err != nil {
		return nil, err
	}
	placementsByLoadID := make(map[string]LoadPlacement, len(placements))
	for _, placement := range placements {
		if placement.EntityID == entity.ID {
			placementsByLoadID[placement.LoadID] = placement
		}
	}
	byNodeID := make(map[string]HostRuntimeInventory, len(inventories))
	for _, inventory := range inventories {
		if inventory.EntityID == entity.ID {
			byNodeID[inventory.NodeID] = inventory
		}
	}
	entries := []ComputerMonitorEntry{}
	for _, node := range c.store.ListNodes() {
		if node.EntityID != entity.ID || !isRuntimePeer(node) {
			continue
		}
		entry := ComputerMonitorEntry{
			NodeID:     node.NodeID,
			Platform:   node.Platform,
			Ownership:  "owned",
			Placement:  node.Placement,
			TrustLevel: node.TrustLevel,
			LastSeen:   node.LastSeen,
			Health: ComputerHealth{
				Status:           "unknown",
				Reasons:          []string{"Computer has not published runtime inventory"},
				PlacementReasons: []string{"Computer has not published runtime inventory"},
			},
		}
		loads, loadErr := c.computerLoadSummary(node.NodeID, entity.ID, placementsByLoadID)
		if loadErr != nil {
			return nil, loadErr
		}
		entry.Loads = loads
		if inventory, found := byNodeID[node.NodeID]; found {
			populateComputerMonitorInventory(&entry, inventory)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func populateComputerMonitorInventory(entry *ComputerMonitorEntry, inventory HostRuntimeInventory) {
	entry.ObservedAt = inventory.ObservedAt
	entry.Health = inventory.Computer.Health
	entry.PackageCount = len(inventory.Computer.Packages)
	for _, pkg := range inventory.Computer.Packages {
		if packageHasRole(pkg, PackageRoleManager) && pkg.SourceKind != "virtualization" {
			entry.ManagerPackageCount++
		}
		if packageHasRole(pkg, PackageRoleBuilder) {
			entry.BuilderPackageCount++
		}
	}
	entry.LinkContextCount = len(inventory.Computer.LinkContexts)
	entry.GuestComputerCount = len(inventory.Computer.GuestComputers)
	for _, context := range inventory.Computer.LinkContexts {
		if context.Status == "available" {
			entry.AvailableLinkContextCount++
		}
	}
	for _, guest := range inventory.Computer.GuestComputers {
		if guest.Status == string(StatusRunning) {
			entry.RunningGuestComputerCount++
		}
	}
}

func (c *ControlPlane) computerLoadSummary(nodeID, entityID string, placements map[string]LoadPlacement) (ComputerLoadSummary, error) {
	records, err := c.loadObservationRepository().ListComputerLoadObservations(nodeID, entityID)
	if err != nil {
		return ComputerLoadSummary{}, err
	}
	summary := ComputerLoadSummary{}
	now := c.now()
	for _, record := range records {
		summary.ObservedLoadCount++
		placementState := computerLoadPlacementState(record.LoadID, nodeID, record.PlacementRevision, placements)
		operatingHere := placementState != ComputerLoadPlacementHistorical
		switch placementState {
		case ComputerLoadPlacementCurrent:
			summary.CurrentPlacementLoadCount++
		case ComputerLoadPlacementUnplanned:
			summary.UnplannedLoadCount++
		default:
			summary.HistoricalLoadCount++
		}
		observation := LoadObservation{ObservedAt: record.ObservedAt}
		if loadObservationFresh(observation, now, loadObservationFailover) {
			summary.FreshLoadCount++
		} else {
			summary.StaleLoadCount++
		}
		if operatingHere {
			if LoadStatus(record.DesiredStatus) == StatusRunning {
				summary.DesiredRunningCount++
			}
			switch LoadStatus(record.Status) {
			case StatusRunning:
				summary.RunningCount++
			case StatusStarting:
				summary.StartingCount++
			case StatusBlocked, StatusApprovalRequired:
				summary.BlockedCount++
			case StatusFailed:
				summary.FailedCount++
			}
			var health HealthState
			if err := json.Unmarshal(record.Health, &health); err == nil && health.Status == HealthUnhealthy {
				summary.UnhealthyCount++
			}
		}
	}
	return summary, nil
}

func cloneEngineInventories(values []EngineInventory) []EngineInventory {
	out := make([]EngineInventory, len(values))
	for index, value := range values {
		out[index] = cloneEngineInventory(value)
	}
	sort.Slice(out, func(i, j int) bool { return enginePriority(out[i].EngineID) < enginePriority(out[j].EngineID) })
	return out
}

func cloneHostRuntimeInventory(value HostRuntimeInventory) HostRuntimeInventory {
	normalizeRuntimeObservationProvenance(&value)
	if value.Schema == "" {
		value.Schema = "xallet.runtime.inventory.v1"
	}
	display := value.DisplayProbe
	display.Capabilities = append([]string{}, value.DisplayProbe.Capabilities...)
	computer := value.Computer
	computer.OCIResourceObservation.Engines = append([]ComputerContainerEngineObservation(nil), value.Computer.OCIResourceObservation.Engines...)
	computer.LinkContexts = append([]ComputerLinkContext(nil), value.Computer.LinkContexts...)
	for index := range computer.LinkContexts {
		computer.LinkContexts[index].Capabilities = append([]string(nil), value.Computer.LinkContexts[index].Capabilities...)
	}
	computer.GuestComputers = cloneComputerGuests(value.Computer.GuestComputers)
	computer.ObservationWarnings = append([]string(nil), value.Computer.ObservationWarnings...)
	computer.Health.Reasons = append([]string(nil), value.Computer.Health.Reasons...)
	computer.Health.PlacementReasons = append([]string(nil), value.Computer.Health.PlacementReasons...)
	value.Engines = cloneEngineInventories(value.Engines)
	value.Packages = cloneHostRuntimePackages(value.Packages)
	value.Workers = append([]HostRuntimeWorker(nil), value.Workers...)
	value.Containers = append([]HostRuntimeContainer(nil), value.Containers...)
	value.Packets = cloneHostRuntimePackets(value.Packets)
	value.Installations = append([]HostRuntimeInstallation(nil), value.Installations...)
	value.Relations = append([]HostRuntimeRelation(nil), value.Relations...)
	value.Computer = computer
	value.DisplayProbe = display
	return value
}

// normalizeRuntimeObservationProvenance keeps every graph observation tied to
// a Package source even when it was produced by an older observer or by a
// development fallback. NodeID and ObservedAt remain the inventory-level
// location and timestamp; these fields identify the Package that supplied the
// individual observation without copying host-private implementation data.
func normalizeRuntimeObservationProvenance(value *HostRuntimeInventory) {
	if value == nil {
		return
	}
	packages := make(map[string]bool, len(value.Packages))
	for index := range value.Packages {
		pkg := &value.Packages[index]
		packages[pkg.ID] = true
		if strings.TrimSpace(pkg.ObservedByPackageID) == "" {
			if source := strings.TrimSpace(pkg.InstalledBy); source != "" && source != pkg.ID {
				pkg.ObservedByPackageID = source
			} else {
				pkg.ObservedByPackageID = localRuntimePackageID
			}
		}
	}
	for index := range value.Workers {
		worker := &value.Workers[index]
		if strings.TrimSpace(worker.ObservedByPackageID) == "" {
			worker.ObservedByPackageID = firstNonEmpty(worker.ManagerPackageID, worker.PackageID, localRuntimePackageID)
		}
	}
	for index := range value.Containers {
		container := &value.Containers[index]
		if strings.TrimSpace(container.ObservedByPackageID) == "" {
			container.ObservedByPackageID = firstNonEmpty(container.ManagerPackageID, localRuntimePackageID)
		}
	}
	for index := range value.Packets {
		packet := &value.Packets[index]
		if strings.TrimSpace(packet.ObservedByPackageID) == "" {
			packet.ObservedByPackageID = localRuntimePackageID
		}
	}
	for index := range value.Installations {
		installation := &value.Installations[index]
		if strings.TrimSpace(installation.ObservedByPackageID) == "" {
			installation.ObservedByPackageID = firstNonEmpty(installation.PackageID, localRuntimePackageID)
		}
	}
	for index := range value.Relations {
		relation := &value.Relations[index]
		if strings.TrimSpace(relation.ObservedByPackageID) == "" {
			if packages[relation.From] {
				relation.ObservedByPackageID = relation.From
			} else {
				relation.ObservedByPackageID = localRuntimePackageID
			}
		}
	}
}

func cloneComputerGuests(values []ComputerGuest) []ComputerGuest {
	return append([]ComputerGuest(nil), values...)
}

func guestComputerRelations(values []HostRuntimeRelation) []HostRuntimeRelation {
	result := make([]HostRuntimeRelation, 0)
	for _, value := range values {
		if value.Kind == packageRelationCreates && strings.HasPrefix(value.To, "computer:guest/") {
			value.Evidence = append([]string(nil), value.Evidence...)
			result = append(result, value)
		}
	}
	return result
}

func (c *ControlPlane) syncComputerInventory(value *HostRuntimeInventory) {
	if value == nil {
		return
	}
	value.Computer.Engines = cloneComputerEngines(value.Engines)
	value.Computer.Installations = append([]HostRuntimeInstallation(nil), value.Installations...)
	value.Computer.Packages = cloneHostRuntimePackages(value.Packages)
	value.Computer.Workers = cloneComputerWorkers(value.Workers)
	value.Computer.Containers = append([]HostRuntimeContainer(nil), value.Containers...)
	value.Computer.Packets = cloneHostRuntimePackets(value.Packets)
	value.Computer.Relations = append([]HostRuntimeRelation(nil), value.Relations...)
	value.Computer.DisplayProbe = value.DisplayProbe
	value.Computer.Health = summarizeComputerHealth(*value, c.now())
}

// cloneComputerWorkers projects live Worker observations into the shared
// Computer graph. Process IDs are useful only to the local supervisor and
// must not become replicated Computer or API data.
func cloneComputerWorkers(values []HostRuntimeWorker) []HostRuntimeWorker {
	cloned := append([]HostRuntimeWorker(nil), values...)
	for index := range cloned {
		cloned[index].PID = 0
	}
	return cloned
}

// cloneComputerEngines keeps placement diagnostics in the local runtime
// inventory while leaving provider error text out of the shared Computer
// graph. The graph needs engine identity and capability state, not native
// command output or transport payloads.
func cloneComputerEngines(values []EngineInventory) []EngineInventory {
	cloned := cloneEngineInventories(values)
	for index := range cloned {
		cloned[index].Error = ""
	}
	return cloned
}

func summarizeComputerHealth(inventory HostRuntimeInventory, now time.Time) ComputerHealth {
	health := ComputerHealth{Status: "healthy", ObservedAt: inventory.ObservedAt}
	if !runtimeInventoryObservedFresh(inventory.ObservedAt, now) {
		health.Status = "stale"
		reason := "runtime inventory is stale"
		if observedAtTooFarFuture(inventory.ObservedAt, now) {
			reason = "runtime inventory timestamp is too far in the future"
		}
		health.Reasons = append(health.Reasons, reason)
		health.PlacementReasons = append(health.PlacementReasons, reason)
		return health
	}
	health.InventoryFresh = true
	degraded := false
	if len(inventory.Computer.ObservationWarnings) > 0 {
		degraded = true
		health.Reasons = append(health.Reasons, inventory.Computer.ObservationWarnings...)
	}
	for _, runtime := range inventory.Engines {
		if !runtime.Available {
			continue
		}
		health.AvailableRuntimeCount++
		if engineReadyForPlacement(runtime) {
			health.ReadyRuntimeCount++
		}
		if !engineReadyForPlacement(runtime) {
			degraded = true
			health.Reasons = append(health.Reasons, "OCI runtime "+string(runtime.EngineID)+" is "+enginePlacementHealth(runtime))
		}
	}
	for _, container := range inventory.Containers {
		health.ObservedContainerCount++
		switch container.Ownership {
		case "managed":
			health.ManagedContainerCount++
			health.ManagedCPUPercent += container.CPUPercent
			health.ManagedMemoryBytes += container.MemoryBytes
			health.ManagedCPUMetricsObserved = health.ManagedCPUMetricsObserved || container.CPUObserved
			health.ManagedMemoryMetricsObserved = health.ManagedMemoryMetricsObserved || container.MemoryObserved
			if strings.EqualFold(container.Health, "unhealthy") {
				health.UnhealthyContainerCount++
			}
		case "observed":
			health.ExternalContainerCount++
			health.ExternalCPUPercent += container.CPUPercent
			health.ExternalMemoryBytes += container.MemoryBytes
			health.ExternalCPUMetricsObserved = health.ExternalCPUMetricsObserved || container.CPUObserved
			health.ExternalMemoryMetricsObserved = health.ExternalMemoryMetricsObserved || container.MemoryObserved
			if strings.EqualFold(container.Health, "unhealthy") {
				health.ExternalUnhealthyContainerCount++
			}
		}
	}
	health.ResourcePressureKnown = inventory.Computer.OCIResourceObservation.ContainerComplete &&
		runtimeInventoryObservedFresh(inventory.Computer.OCIResourceObservation.ObservedAt, now)
	if !health.ResourcePressureKnown {
		switch {
		case !inventory.Computer.OCIResourceObservation.ContainerComplete:
			health.ResourcePressureReason = "OCI Container observation is incomplete"
		case observedAtTooFarFuture(inventory.Computer.OCIResourceObservation.ObservedAt, now):
			health.ResourcePressureReason = "OCI resource observation timestamp is too far in the future"
		default:
			health.ResourcePressureReason = "OCI resource observation is stale"
		}
	}
	if health.ResourcePressureKnown {
		for _, container := range inventory.Containers {
			if strings.EqualFold(container.Status, "running") && (!container.CPUObserved || !container.MemoryObserved) {
				health.ResourcePressureKnown = false
				health.ResourcePressureReason = "one or more running Containers have incomplete CPU or memory metrics"
				break
			}
		}
	}
	if health.UnhealthyContainerCount > 0 {
		degraded = true
		health.Reasons = append(health.Reasons, "one or more Xallet-managed containers are unhealthy")
	}
	if degraded {
		health.Status = "degraded"
	}
	health.PlacementReady = health.InventoryFresh && health.ReadyRuntimeCount > 0
	if !health.PlacementReady {
		switch {
		case health.AvailableRuntimeCount > 0:
			health.PlacementReasons = append(health.PlacementReasons, "OCI runtime services were found, but none is healthy enough for new placement")
		case computerHasInstalledOCIManagerPackage(inventory):
			health.PlacementReasons = append(health.PlacementReasons, "Container Manager Packages are installed, but no OCI runtime service is ready for new placement")
		default:
			health.PlacementReasons = append(health.PlacementReasons, "no Container Manager Package or OCI runtime service is available for new placement")
		}
	}
	return health
}

// computerHasInstalledOCIManagerPackage distinguishes software discovery from
// runtime-service readiness. A Docker, Podman, or Apple Container command can
// be installed while its daemon, machine, or platform service cannot accept
// new work; Package presence must remain visible without making placement
// appear ready.
func computerHasInstalledOCIManagerPackage(inventory HostRuntimeInventory) bool {
	for _, pkg := range inventory.Packages {
		if pkg.RuntimeID != "" || containsStringValue(pkg.Capabilities, "oci.containers") {
			return true
		}
	}
	return false
}

func cloneHostRuntimePackages(values []HostRuntimePackage) []HostRuntimePackage {
	cloned := append([]HostRuntimePackage(nil), values...)
	for index := range cloned {
		cloned[index].Roles = append([]PackageRole(nil), values[index].Roles...)
		cloned[index].Capabilities = append([]string(nil), values[index].Capabilities...)
	}
	return cloned
}

func cloneHostRuntimePackets(values []HostRuntimePacket) []HostRuntimePacket {
	cloned := append([]HostRuntimePacket(nil), values...)
	for index := range cloned {
		cloned[index].Capabilities = append([]string(nil), values[index].Capabilities...)
		cloned[index].Volume = clonePacketVolumeSummary(values[index].Volume)
		cloned[index].Network = clonePacketNetworkSummary(values[index].Network)
		cloned[index].Peripheral = clonePacketPeripheralSummary(values[index].Peripheral)
	}
	return cloned
}

func clonePacketVolumeSummary(value *packetprotocol.VolumeSummary) *packetprotocol.VolumeSummary {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func clonePacketNetworkSummary(value *packetprotocol.NetworkSummary) *packetprotocol.NetworkSummary {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func clonePacketPeripheralSummary(value *packetprotocol.PeripheralSummary) *packetprotocol.PeripheralSummary {
	if value == nil {
		return nil
	}
	clone := *value
	return &clone
}

func uniquePackageRoles(values []PackageRole) []PackageRole {
	seen := map[PackageRole]bool{}
	result := make([]PackageRole, 0, len(values))
	for _, role := range values {
		if !seen[role] {
			seen[role] = true
			result = append(result, role)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func mergeRuntimePackages(values []HostRuntimePackage) []HostRuntimePackage {
	byID := map[string]HostRuntimePackage{}
	for _, pkg := range values {
		if pkg.ID == "" {
			continue
		}
		if existing, ok := byID[pkg.ID]; ok && existing.ObservedAt.After(pkg.ObservedAt) {
			continue
		}
		pkg.Roles = uniquePackageRoles(pkg.Roles)
		pkg.Capabilities = uniqueSortedStrings(pkg.Capabilities)
		byID[pkg.ID] = pkg
	}
	result := make([]HostRuntimePackage, 0, len(byID))
	for _, pkg := range byID {
		result = append(result, pkg)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func mergeRuntimePackets(values []HostRuntimePacket) []HostRuntimePacket {
	byID := map[string]HostRuntimePacket{}
	for _, packet := range values {
		if packet.ID == "" {
			continue
		}
		if existing, ok := byID[packet.ID]; ok && existing.ObservedAt.After(packet.ObservedAt) {
			continue
		}
		packet.Capabilities = uniqueSortedStrings(packet.Capabilities)
		byID[packet.ID] = packet
	}
	result := make([]HostRuntimePacket, 0, len(byID))
	for _, packet := range byID {
		result = append(result, packet)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

func mergeRuntimeRelations(values []HostRuntimeRelation) []HostRuntimeRelation {
	byKey := map[string]HostRuntimeRelation{}
	for _, relation := range values {
		if relation.From == "" || relation.To == "" || relation.Kind == "" {
			continue
		}
		key := relation.From + "\x00" + relation.Kind + "\x00" + relation.To
		if existing, ok := byKey[key]; !ok || existing.ObservedAt.Before(relation.ObservedAt) {
			byKey[key] = relation
		}
	}
	result := make([]HostRuntimeRelation, 0, len(byKey))
	for _, relation := range byKey {
		result = append(result, relation)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].From == result[j].From {
			return result[i].To < result[j].To
		}
		return result[i].From < result[j].From
	})
	return result
}

func (s *Server) PublishLocalRuntimeInventory(ctx context.Context) (HostRuntimeInventory, error) {
	control, ok := s.routing()
	if !ok {
		return HostRuntimeInventory{}, ErrControlPlaneNotConfigured
	}
	value, err := control.PublishLocalRuntimeInventoryContext(ctx, s.supervisor.ProbeEngineInventory(ctx))
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	value, err = control.ObserveLocalOCIResources(ctx, s.containerEngines)
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	// Observation-only Computers are local and do not advertise control,
	// replication, handoff, or peer-gateway endpoints.
	if value.EntityID != "" {
		if err := s.publishRemoteLoadEndpoint(control, value.NodeID); err != nil {
			return HostRuntimeInventory{}, err
		}
	}
	return value, nil
}

func (s *Server) publishRemoteLoadEndpoint(control *ControlPlane, nodeID string) error {
	if s.controlAdvertiseURL == "" {
		return nil
	}
	enabled := true
	if _, err := control.UpsertEndpoint(nodeID, NodeEndpointInput{
		ID:         "ep-runtime-control-" + nodeID,
		Capability: "runtime.load.control",
		URL:        s.controlAdvertiseURL + "/api/loads",
		Enabled:    &enabled,
	}); err != nil {
		return err
	}
	if _, err := control.UpsertEndpoint(nodeID, NodeEndpointInput{
		ID:         "ep-sync-control-" + nodeID,
		Capability: "sync.control",
		URL:        s.controlAdvertiseURL + "/api/replication/events",
		Enabled:    &enabled,
	}); err != nil {
		return err
	}
	if _, err := control.UpsertEndpoint(nodeID, NodeEndpointInput{
		ID:         "ep-worker-handoff-" + nodeID,
		Capability: workerHandoffEndpointCapability,
		URL:        s.controlAdvertiseURL + "/api/worker-handoffs",
		Enabled:    &enabled,
	}); err != nil {
		return err
	}
	if endpoint := s.peerGatewayEndpointURL(); endpoint != "" {
		parsed, err := url.Parse(endpoint)
		if err != nil {
			return fmt.Errorf("parse peer gateway endpoint: %w", err)
		}
		// Cross-Computer XNI request bodies must never be sent to a plain HTTP
		// peer gateway. Keep the endpoint record disabled on a local development
		// URL so other Computers can diagnose why route binding is blocked.
		peerGatewayEnabled := parsed.Scheme == "https"
		if _, err := control.UpsertEndpoint(nodeID, NodeEndpointInput{
			ID:         "ep-peer-gateway-" + nodeID,
			Capability: peerGatewayCapability,
			URL:        endpoint,
			Enabled:    &peerGatewayEnabled,
		}); err != nil {
			return err
		}
	}
	if _, err := control.UpsertEndpoint(nodeID, NodeEndpointInput{
		ID:         "ep-xsi-handoff-" + nodeID,
		Capability: snapshotHandoffControlCapability,
		URL:        s.controlAdvertiseURL + "/api/volumes",
		Enabled:    &enabled,
	}); err != nil {
		return err
	}
	return nil
}
