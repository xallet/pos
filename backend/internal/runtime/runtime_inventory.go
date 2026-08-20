package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"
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
	entity, err := c.GetEntity()
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	observedAt := c.now()
	layers := discoverComputerToolchainLayers(ctx, observedAt)
	previous, previousErr := c.GetHostRuntimeInventory(identity.NodeID)
	previousHealth := ComputerHealth{}
	if previousErr == nil {
		previousHealth = previous.Computer.Health
	}
	if previousErr == nil {
		layers = append(layers, c.reobserveServiceLayers(ctx, previous.Layers, observedAt)...)
	}
	capabilities := []string{"runtime.oci"}
	for _, layer := range layers {
		capabilities = append(capabilities, layer.Capabilities...)
	}
	displayProbe := probeHostRuntimeDisplayContext(ctx)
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
		if existing.EntityID != entity.ID {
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
	computer := probeComputer(observedAt)
	computer.Processes = observeComputerProcesses(ctx)
	value := HostRuntimeInventory{
		Schema:       "xallet.runtime.inventory.v1",
		NodeID:       identity.NodeID,
		EntityID:     entity.ID,
		Computer:     computer,
		Engines:      cloneEngineInventories(engines),
		Layers:       layers,
		DisplayProbe: displayProbe,
		ObservedAt:   observedAt,
	}
	var managerRelations []HostRuntimeRelation
	value.Managers, value.Packages, managerRelations = discoverPackageManagers(ctx)
	value.Managers = append(value.Managers, computerBrowserManagers(observedAt)...)
	value.Managers = append(value.Managers, displayRuntimeManagers(displayProbe, observedAt)...)
	value.Layers = append(value.Layers, computerOCILayers(engines, observedAt)...)
	virtualizerManagers, virtualizerLayers, virtualizerRelations := computerVirtualizerManagers(observedAt)
	value.Managers = append(value.Managers, virtualizerManagers...)
	value.Layers = append(value.Layers, virtualizerLayers...)
	value.Relations = append(value.Relations, managerRelations...)
	value.Relations = append(value.Relations, virtualizerRelations...)
	value.Relations = append(value.Relations, browserManagerPackageRelations(value.Managers, value.Packages, observedAt)...)
	value.Layers, managerRelations = linkToolchainLayers(value.Layers, value.Packages, observedAt)
	value.Relations = append(value.Relations, managerRelations...)
	if previousErr == nil {
		value.Computer.BrowserContexts = append([]ComputerBrowserContext(nil), previous.Computer.BrowserContexts...)
		value.Computer.GuestComputers = cloneComputerGuests(previous.Computer.GuestComputers)
		value.Relations = append(value.Relations, guestComputerRelations(previous.Relations)...)
	}
	c.syncComputerInventory(&value)
	if err := c.applyHostRuntimeInventory(value); err != nil {
		return HostRuntimeInventory{}, err
	}
	c.audit(entity.ID, "HOST_RUNTIME_INVENTORY_UPDATED", identity.NodeID, map[string]any{"engineCount": len(engines)})
	c.recordComputerHealthTransition(entity.ID, identity.NodeID, previousHealth, value.Computer.Health)
	c.control("HOST_RUNTIME_INVENTORY_UPDATED", entity.ID, map[string]any{"nodeId": identity.NodeID})
	return cloneHostRuntimeInventory(value), nil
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
	c.control("COMPUTER_HEALTH_CHANGED", entityID, map[string]any{
		"nodeId": nodeID, "previousStatus": previous.Status, "status": current.Status,
		"previousPlacementReady": previous.PlacementReady, "placementReady": current.PlacementReady,
		"resourcePressureKnown": current.ResourcePressureKnown, "resourcePressureReason": current.ResourcePressureReason,
	})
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
		staleContexts := markStaleBrowserContexts(&inventory, c.now())
		if computerHealthEquivalent(previous, current) && len(staleContexts) == 0 {
			continue
		}
		if err := c.applyHostRuntimeInventory(inventory); err != nil {
			return err
		}
		c.recordComputerHealthTransition(entity.ID, inventory.NodeID, previous, current)
		for _, contextID := range staleContexts {
			c.audit(entity.ID, "BROWSER_CONTEXT_STALE", contextID, nil)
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
	var payload string
	if err := c.db.QueryRow(`SELECT environment FROM host_runtime_inventories WHERE node_id=?`, nodeID).Scan(&payload); err != nil {
		return ComputerHealth{}, err
	}
	var computer Computer
	if err := json.Unmarshal([]byte(payload), &computer); err != nil {
		return ComputerHealth{}, err
	}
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

func (c *ControlPlane) reobserveServiceLayers(ctx context.Context, previous []HostRuntimeLayer, observedAt time.Time) []HostRuntimeLayer {
	layers := []HostRuntimeLayer{}
	for _, layer := range previous {
		if !strings.HasPrefix(layer.ID, "layer:service/") {
			continue
		}
		serviceID := strings.TrimPrefix(layer.ID, "layer:service/")
		service, found := c.store.catalog.GetByServiceID(serviceID)
		if !found {
			continue
		}
		target, supported := service.Hosts[c.store.host]
		if !supported || !target.Enabled || target.Driver == nil || strings.TrimSpace(target.Driver.Binary) == "" {
			continue
		}
		if _, err := exec.LookPath(target.Driver.Binary); err != nil {
			continue
		}
		version := ""
		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if output, err := exec.CommandContext(probeCtx, target.Driver.Binary, "--version").CombinedOutput(); err == nil {
			version = normalizeToolchainVersion(string(output))
		}
		cancel()
		capabilities := runtimeAndBuildCapabilities(service.Capabilities)
		if len(capabilities) == 0 {
			continue
		}
		layers = append(layers, HostRuntimeLayer{Schema: "xallet.runtime.layer.v1", ID: layer.ID, Name: serviceID, Kind: "service", SourceKind: "package", Version: version, Capabilities: capabilities, ObservedAt: observedAt})
	}
	return layers
}

func (c *ControlPlane) applyHostRuntimeInventory(value HostRuntimeInventory) error {
	node, ok := c.store.GetNode(value.NodeID)
	if !ok {
		return ErrNodeNotFound
	}
	if value.EntityID == "" || node.EntityID != value.EntityID || !isRuntimePeer(node) {
		return errors.New("runtime inventory must belong to a host node in the entity")
	}
	if err := validateContainerOwnership(value.Objects); err != nil {
		return err
	}
	c.syncComputerInventory(&value)
	payload, err := json.Marshal(value.Engines)
	if err != nil {
		return err
	}
	displayPayload, err := json.Marshal(value.DisplayProbe)
	if err != nil {
		return err
	}
	objectsPayload, err := json.Marshal(value.Objects)
	if err != nil {
		return err
	}
	layersPayload, err := json.Marshal(value.Layers)
	if err != nil {
		return err
	}
	relationsPayload, err := json.Marshal(value.Relations)
	if err != nil {
		return err
	}
	managersPayload, err := json.Marshal(value.Managers)
	if err != nil {
		return err
	}
	packagesPayload, err := json.Marshal(value.Packages)
	if err != nil {
		return err
	}
	environmentPayload, err := json.Marshal(value.Computer)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(
		`INSERT INTO host_runtime_inventories(node_id,entity_id,environment,engines,objects,layers,relations,managers,packages,display,observed_at) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(node_id) DO UPDATE SET entity_id=excluded.entity_id,environment=excluded.environment,engines=excluded.engines,objects=excluded.objects,layers=excluded.layers,relations=excluded.relations,managers=excluded.managers,packages=excluded.packages,display=excluded.display,observed_at=excluded.observed_at`,
		value.NodeID,
		value.EntityID,
		string(environmentPayload),
		string(payload),
		string(objectsPayload),
		string(layersPayload),
		string(relationsPayload),
		string(managersPayload), string(packagesPayload),
		string(displayPayload),
		timeText(value.ObservedAt),
	)
	return err
}

// validateContainerOwnership makes the ownership boundary explicit in the
// development model. A Computer may observe any OCI container, but a
// container must declare whether it is Xallet-managed or externally observed;
// source is provenance, not an implicit ownership fallback.
func validateContainerOwnership(objects []HostRuntimeObject) error {
	for _, object := range objects {
		if object.Kind != HostRuntimeKindContainer && object.Kind != HostRuntimeKindNetwork && object.Kind != HostRuntimeKindVolume {
			return errors.New("Computer inventory objects must be OCI container, network, or volume observations")
		}
		if object.Name != "" || object.PID != 0 || object.ParentID != "" {
			return errors.New("Computer OCI observations must not include host process details")
		}
		switch object.Ownership {
		case "managed":
			if object.Source != "xallet-runtime" {
				return errors.New("managed OCI resource observation must use xallet-runtime source")
			}
		case "observed":
			if object.Source != "oci-runtime" {
				return errors.New("observed OCI resource observation must use oci-runtime source")
			}
		default:
			return errors.New("OCI resource observation ownership must be managed or observed")
		}
	}
	return nil
}

// RecordVerifiedServiceLayer adds a Layer supplied by a registry scripted-load
// service after its declared binary has been found locally. The binary path is
// intentionally discarded; Computer inventory records only portable identity
// and an observed version.
func (c *ControlPlane) RecordVerifiedServiceLayer(ctx context.Context, serviceID string, capabilities []string, binary string) error {
	serviceID = strings.TrimSpace(serviceID)
	binary = strings.TrimSpace(binary)
	if serviceID == "" || binary == "" {
		return errors.New("service id and binary are required to verify a service Layer")
	}
	provided := runtimeAndBuildCapabilities(capabilities)
	if len(provided) == 0 {
		return fmt.Errorf("service %s does not provide a runtime or build Layer", serviceID)
	}
	if _, err := exec.LookPath(binary); err != nil {
		return fmt.Errorf("service binary %q is not available: %w", binary, err)
	}
	version := ""
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	if output, err := exec.CommandContext(probeCtx, binary, "--version").CombinedOutput(); err == nil {
		version = normalizeToolchainVersion(string(output))
	}
	cancel()
	identity, err := c.store.LocalIdentity()
	if err != nil {
		return err
	}
	inventory, err := c.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	layerID := "layer:service/" + serviceID
	layers := make([]HostRuntimeLayer, 0, len(inventory.Layers)+1)
	for _, layer := range inventory.Layers {
		if layer.ID != layerID {
			layers = append(layers, layer)
		}
	}
	layers = append(layers, HostRuntimeLayer{
		Schema: "xallet.runtime.layer.v1", ID: layerID, Name: serviceID, Kind: "service",
		Version: version, Capabilities: provided, ObservedAt: now,
	})
	sort.Slice(layers, func(i, j int) bool { return layers[i].ID < layers[j].ID })
	inventory.Layers = layers
	inventory.ObservedAt = now
	if err := c.applyHostRuntimeInventory(inventory); err != nil {
		return err
	}
	c.audit(inventory.EntityID, "SERVICE_LAYER_VERIFIED", identity.NodeID, map[string]any{"serviceId": serviceID, "capabilities": provided})
	return nil
}

func runtimeAndBuildCapabilities(capabilities []string) []string {
	provided := make([]string, 0, len(capabilities))
	for _, capability := range capabilities {
		capability = strings.TrimSpace(capability)
		if strings.HasPrefix(capability, "runtime.") || strings.HasPrefix(capability, "build.") {
			provided = append(provided, capability)
		}
	}
	return uniqueSortedStrings(provided)
}

func (c *ControlPlane) GetHostRuntimeInventory(nodeID string) (HostRuntimeInventory, error) {
	var value HostRuntimeInventory
	var environment, engines, objects, layers, relations, managers, packages, displayPayload, observed string
	err := c.db.QueryRow(
		`SELECT node_id,entity_id,environment,engines,objects,layers,relations,managers,packages,display,observed_at FROM host_runtime_inventories WHERE node_id=?`,
		nodeID,
	).Scan(&value.NodeID, &value.EntityID, &environment, &engines, &objects, &layers, &relations, &managers, &packages, &displayPayload, &observed)
	if err != nil {
		return value, err
	}
	if environment != "" {
		if err := json.Unmarshal([]byte(environment), &value.Computer); err != nil {
			return HostRuntimeInventory{}, err
		}
	}
	if err := json.Unmarshal([]byte(engines), &value.Engines); err != nil {
		return HostRuntimeInventory{}, err
	}
	if objects != "" {
		if err := json.Unmarshal([]byte(objects), &value.Objects); err != nil {
			return HostRuntimeInventory{}, err
		}
		if err := validateContainerOwnership(value.Objects); err != nil {
			return HostRuntimeInventory{}, err
		}
	}
	_ = json.Unmarshal([]byte(layers), &value.Layers)
	_ = json.Unmarshal([]byte(relations), &value.Relations)
	_ = json.Unmarshal([]byte(managers), &value.Managers)
	_ = json.Unmarshal([]byte(packages), &value.Packages)
	if displayPayload != "" {
		if err := json.Unmarshal([]byte(displayPayload), &value.DisplayProbe); err != nil {
			return HostRuntimeInventory{}, err
		}
	}
	if value.Schema == "" {
		value.Schema = "xallet.runtime.inventory.v1"
	}
	value.ObservedAt = parseTime(observed)
	c.syncComputerInventory(&value)
	return value, nil
}

func (c *ControlPlane) ListHostRuntimeInventories() ([]HostRuntimeInventory, error) {
	rows, err := c.db.Query(`SELECT node_id,entity_id,environment,engines,objects,layers,relations,managers,packages,display,observed_at FROM host_runtime_inventories ORDER BY node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []HostRuntimeInventory{}
	for rows.Next() {
		var value HostRuntimeInventory
		var environment, engines, objects, layers, relations, managers, packages, displayPayload, observed string
		if err := rows.Scan(&value.NodeID, &value.EntityID, &environment, &engines, &objects, &layers, &relations, &managers, &packages, &displayPayload, &observed); err != nil {
			return nil, err
		}
		if environment != "" {
			if err := json.Unmarshal([]byte(environment), &value.Computer); err != nil {
				return nil, err
			}
		}
		if err := json.Unmarshal([]byte(engines), &value.Engines); err != nil {
			return nil, err
		}
		if objects != "" {
			if err := json.Unmarshal([]byte(objects), &value.Objects); err != nil {
				return nil, err
			}
			if err := validateContainerOwnership(value.Objects); err != nil {
				return nil, err
			}
		}
		_ = json.Unmarshal([]byte(layers), &value.Layers)
		_ = json.Unmarshal([]byte(relations), &value.Relations)
		_ = json.Unmarshal([]byte(managers), &value.Managers)
		_ = json.Unmarshal([]byte(packages), &value.Packages)
		if displayPayload != "" {
			if err := json.Unmarshal([]byte(displayPayload), &value.DisplayProbe); err != nil {
				return nil, err
			}
		}
		if value.Schema == "" {
			value.Schema = "xallet.runtime.inventory.v1"
		}
		value.ObservedAt = parseTime(observed)
		c.syncComputerInventory(&value)
		values = append(values, value)
	}
	return values, rows.Err()
}

// ListComputerMonitorEntries returns the compact operator view for every host
// node in the active entity. A host without an inventory is intentionally kept
// in the result: unknown inventory must be visible to an operator, rather than
// being mistaken for a healthy Computer that simply disappeared from a list.
func (c *ControlPlane) ListComputerMonitorEntries() ([]ComputerMonitorEntry, error) {
	entity, err := c.GetEntity()
	if err != nil {
		return nil, err
	}
	inventories, err := c.ListHostRuntimeInventories()
	if err != nil {
		return nil, err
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
			entry.ObservedAt = inventory.ObservedAt
			entry.Health = inventory.Computer.Health
			for _, manager := range inventory.Computer.Managers {
				if manager.ManagerType != "virtualizer" {
					entry.ManagerCount++
				}
			}
			for _, layer := range inventory.Computer.Layers {
				if isProductSoftwareLayer(layer) {
					entry.LayerCount++
				}
			}
			entry.BrowserContextCount = len(inventory.Computer.BrowserContexts)
			entry.GuestComputerCount = len(inventory.Computer.GuestComputers)
			for _, context := range inventory.Computer.BrowserContexts {
				if context.Status == "available" {
					entry.AvailableBrowserContextCount++
				}
			}
			for _, guest := range inventory.Computer.GuestComputers {
				if guest.Status == string(StatusRunning) {
					entry.RunningGuestComputerCount++
				}
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (c *ControlPlane) computerLoadSummary(nodeID, entityID string, placements map[string]LoadPlacement) (ComputerLoadSummary, error) {
	rows, err := c.db.Query(`SELECT load_id,placement_revision,desired_status,status,health,observed_at FROM load_observations WHERE node_id=? AND entity_id=?`, nodeID, entityID)
	if err != nil {
		return ComputerLoadSummary{}, err
	}
	defer rows.Close()
	summary := ComputerLoadSummary{}
	now := c.now()
	for rows.Next() {
		var loadID, desired, status, healthPayload, observed string
		var revision int
		if err := rows.Scan(&loadID, &revision, &desired, &status, &healthPayload, &observed); err != nil {
			return ComputerLoadSummary{}, err
		}
		summary.ObservedLoadCount++
		placementState := computerLoadPlacementState(loadID, nodeID, revision, placements)
		operatingHere := placementState != ComputerLoadPlacementHistorical
		switch placementState {
		case ComputerLoadPlacementCurrent:
			summary.CurrentPlacementLoadCount++
		case ComputerLoadPlacementUnplanned:
			summary.UnplannedLoadCount++
		default:
			summary.HistoricalLoadCount++
		}
		observation := LoadObservation{ObservedAt: parseTime(observed)}
		if loadObservationFresh(observation, now, loadObservationFailover) {
			summary.FreshLoadCount++
		} else {
			summary.StaleLoadCount++
		}
		if operatingHere {
			if LoadStatus(desired) == StatusRunning {
				summary.DesiredRunningCount++
			}
			switch LoadStatus(status) {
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
			if err := json.Unmarshal([]byte(healthPayload), &health); err == nil && health.Status == HealthUnhealthy {
				summary.UnhealthyCount++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return ComputerLoadSummary{}, err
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
	if value.Schema == "" {
		value.Schema = "xallet.runtime.inventory.v1"
	}
	display := value.DisplayProbe
	display.Capabilities = append([]string{}, value.DisplayProbe.Capabilities...)
	computer := value.Computer
	computer.OCIResourceObservation.Engines = append([]ComputerContainerEngineObservation(nil), value.Computer.OCIResourceObservation.Engines...)
	computer.BrowserContexts = append([]ComputerBrowserContext(nil), value.Computer.BrowserContexts...)
	for index := range computer.BrowserContexts {
		computer.BrowserContexts[index].Capabilities = append([]string(nil), value.Computer.BrowserContexts[index].Capabilities...)
	}
	computer.GuestComputers = cloneComputerGuests(value.Computer.GuestComputers)
	computer.Health.Reasons = append([]string(nil), value.Computer.Health.Reasons...)
	computer.Health.PlacementReasons = append([]string(nil), value.Computer.Health.PlacementReasons...)
	value.Engines = cloneEngineInventories(value.Engines)
	value.Objects = append([]HostRuntimeObject(nil), value.Objects...)
	value.Layers = cloneHostRuntimeLayers(value.Layers)
	value.Relations = append([]HostRuntimeRelation(nil), value.Relations...)
	value.Computer = computer
	value.DisplayProbe = display
	return value
}

func cloneComputerGuests(values []ComputerGuest) []ComputerGuest {
	return append([]ComputerGuest(nil), values...)
}

func guestComputerRelations(values []HostRuntimeRelation) []HostRuntimeRelation {
	result := make([]HostRuntimeRelation, 0)
	for _, value := range values {
		if value.Kind == "creates-computer" && strings.HasPrefix(value.To, "computer:guest/") {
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
	value.Computer.Engines = cloneEngineInventories(value.Engines)
	value.Computer.Managers = append([]HostRuntimeManager(nil), value.Managers...)
	value.Computer.Packages = append([]HostRuntimePackage(nil), value.Packages...)
	value.Computer.Objects = append([]HostRuntimeObject(nil), value.Objects...)
	value.Computer.Layers = cloneHostRuntimeLayers(value.Layers)
	value.Computer.Relations = append([]HostRuntimeRelation(nil), value.Relations...)
	value.Computer.DisplayProbe = value.DisplayProbe
	value.Computer.Health = summarizeComputerHealth(*value, c.now())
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
	for _, object := range inventory.Objects {
		switch object.Kind {
		case HostRuntimeKindNetwork:
			if object.Ownership == "managed" {
				health.ManagedNetworkCount++
			} else if object.Ownership == "observed" {
				health.ExternalNetworkCount++
			}
			continue
		case HostRuntimeKindVolume:
			if object.Ownership == "managed" {
				health.ManagedVolumeCount++
			} else if object.Ownership == "observed" {
				health.ExternalVolumeCount++
			}
			continue
		case HostRuntimeKindContainer:
			// Continue into the resource-pressure calculation below.
		default:
			continue
		}
		health.ObservedContainerCount++
		switch object.Ownership {
		case "managed":
			health.ManagedContainerCount++
			health.ManagedCPUPercent += object.CPUPercent
			health.ManagedMemoryBytes += object.MemoryBytes
			health.ManagedCPUMetricsObserved = health.ManagedCPUMetricsObserved || object.CPUObserved
			health.ManagedMemoryMetricsObserved = health.ManagedMemoryMetricsObserved || object.MemoryObserved
			if strings.EqualFold(object.Health, "unhealthy") {
				health.UnhealthyContainerCount++
			}
		case "observed":
			health.ExternalContainerCount++
			health.ExternalCPUPercent += object.CPUPercent
			health.ExternalMemoryBytes += object.MemoryBytes
			health.ExternalCPUMetricsObserved = health.ExternalCPUMetricsObserved || object.CPUObserved
			health.ExternalMemoryMetricsObserved = health.ExternalMemoryMetricsObserved || object.MemoryObserved
			if strings.EqualFold(object.Health, "unhealthy") {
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
		for _, object := range inventory.Objects {
			if object.Kind == HostRuntimeKindContainer && strings.EqualFold(object.Status, "running") && (!object.CPUObserved || !object.MemoryObserved) {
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
		if health.AvailableRuntimeCount == 0 {
			health.PlacementReasons = append(health.PlacementReasons, "no OCI runtime is available for new placement")
		} else {
			health.PlacementReasons = append(health.PlacementReasons, "no available OCI runtime is ready for new placement")
		}
	}
	return health
}

func cloneHostRuntimeLayers(values []HostRuntimeLayer) []HostRuntimeLayer {
	cloned := append([]HostRuntimeLayer(nil), values...)
	for index := range cloned {
		cloned[index].Capabilities = append([]string(nil), values[index].Capabilities...)
	}
	return cloned
}

func (s *Server) handleRuntimeInventories(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	values, err := control.ListHostRuntimeInventories()
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, map[string]any{"inventories": values}, http.StatusOK)
}

func (s *Server) handleLocalRuntimeInventory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	value, err := s.PublishLocalRuntimeInventory(r.Context())
	if err != nil {
		routingError(w, err)
		return
	}
	// An explicit inventory refresh is an operator action as well as a monitor
	// update. Reconcile immediately so newly available (or newly blocked)
	// Computer foundations are reflected in Pocket Items without waiting for
	// the periodic supervisor tick.
	s.supervisor.WakeReconciler()
	writeJSON(w, value, http.StatusOK)
}

func (s *Server) PublishLocalRuntimeInventory(ctx context.Context) (HostRuntimeInventory, error) {
	control, ok := s.routing()
	if !ok {
		return HostRuntimeInventory{}, ErrControlPlaneNotConfigured
	}
	value, err := control.PublishLocalRuntimeInventoryContext(ctx, s.engines.ProbeAll(ctx))
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	value, err = control.ObserveLocalOCIResources(ctx, s.containerEngines)
	if err != nil {
		return HostRuntimeInventory{}, err
	}
	if err := s.publishRemoteLoadEndpoint(control, value.NodeID); err != nil {
		return HostRuntimeInventory{}, err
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
