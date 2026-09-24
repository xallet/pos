package runtime

import (
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// InterfacePlugin and its route/facade contracts are public Interface Package
// types. Runtime aliases retain the host-facing API while keeping HTTP plugin
// mechanics outside the kernel runtime package.
type InterfacePlugin = httpinterface.Plugin
type InterfaceRoute = httpinterface.Route
type InterfacePluginDescriptor = httpinterface.Descriptor
type InterfaceFacade = httpinterface.Facade

func NewV1InterfacePlugin() InterfacePlugin { return httpinterface.NewV1Plugin() }
func NewLegacyAPIPlugin() InterfacePlugin   { return httpinterface.NewLegacyPlugin() }
func NewRegistryInterfacePlugin() InterfacePlugin {
	return httpinterface.NewRegistryPlugin()
}
func NewControlPlaneInterfacePlugin() InterfacePlugin {
	return httpinterface.NewControlPlanePlugin()
}
func NewRuntimeInterfacePlugin() InterfacePlugin {
	return httpinterface.NewRuntimePlugin()
}
func NewStorageInterfacePlugin() InterfacePlugin {
	return httpinterface.NewStoragePlugin()
}
func NewDisplayInterfacePlugin() InterfacePlugin {
	return httpinterface.NewDisplayPlugin()
}
func NewLinkInterfacePlugin() InterfacePlugin { return httpinterface.NewLinkPlugin() }

// NewLegacyCompatibilityInterfacePlugin keeps the old `/api` implementation
// surface available as one explicitly selected interface contribution. The
// Kernel still supplies facade sources, but it no longer mounts these routes
// merely because a Server was constructed.
func NewLegacyCompatibilityInterfacePlugin() InterfacePlugin {
	return legacyCompatibilityInterfacePlugin{plugins: []InterfacePlugin{
		NewLegacyAPIPlugin(), NewRegistryInterfacePlugin(), NewControlPlaneInterfacePlugin(),
		NewRuntimeInterfacePlugin(), NewStorageInterfacePlugin(), NewDisplayInterfacePlugin(), NewLinkInterfacePlugin(),
	}}
}

type legacyCompatibilityInterfacePlugin struct{ plugins []InterfacePlugin }

func (plugin legacyCompatibilityInterfacePlugin) Descriptor() InterfacePluginDescriptor {
	return InterfacePluginDescriptor{ID: "xallet-api-legacy", Version: "1.0.0", Prefix: "/api"}
}

func (plugin legacyCompatibilityInterfacePlugin) Routes(facade InterfaceFacade) []InterfaceRoute {
	routes := make([]InterfaceRoute, 0)
	for _, child := range plugin.plugins {
		if child != nil {
			routes = append(routes, child.Routes(facade)...)
		}
	}
	return routes
}

type serverInterfaceFacade struct{ server *Server }

func (f serverInterfaceFacade) V1Handler() http.Handler {
	// V1 route ownership lives in backend/interfaces/http. This fallback keeps
	// the facade contract safe for optional hosts that expose no V1 sources.
	return http.NotFoundHandler()
}

func (f serverInterfaceFacade) LegacyRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/discovery", Handler: httpinterface.NewDiscoveryHandler(discoveryInterfaceSource{server: s})},
		{Pattern: "/api/hosts", Handler: httpinterface.NewLegacyHostsHandler(legacyCatalogSource{server: s})},
		{Pattern: "/api/catalog", Handler: httpinterface.NewLegacyCatalogHandler(legacyCatalogSource{server: s})},
	}
}

func (f serverInterfaceFacade) RuntimeRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/inventories", Handler: httpinterface.NewRuntimeInventoriesHandler(runtimeInventorySource{server: s})},
		{Pattern: "/api/inventories/local", Handler: httpinterface.NewLocalRuntimeInventoryHandler(runtimeInventorySource{server: s})},
		{Pattern: "/api/runtime/providers", Handler: httpinterface.NewRuntimeProviderHandler(runtimeProviderSource{server: s})},
		{Pattern: "/api/route-leases", Handler: httpinterface.NewRouteLeaseHandler(routeLeaseSource{server: s})},
		{Pattern: "/api/route-leases/", Handler: httpinterface.NewRouteLeaseHandler(routeLeaseSource{server: s})},
		{Pattern: "/api/adapters/", Handler: httpinterface.NewEventHandler(eventInterfaceSource{server: s})},
		{Pattern: "/api/loads", Handler: httpinterface.NewLoadCollectionHandler(loadInterfaceSource{server: s})},
		{Pattern: "/api/loads/exec", Handler: httpinterface.NewLoadExecHandler(loadExecInterfaceSource{server: s})},
		{Pattern: "/api/loads/{loadID}/exec", Handler: httpinterface.NewLoadExecActionHandler(loadExecActionInterfaceSource{server: s})},
		{Pattern: "/api/loads/{loadID}/logs", Handler: httpinterface.NewLoadRuntimeHandler(loadRuntimeInterfaceSource{server: s}, nil)},
		{Pattern: "/api/loads/{loadID}/placement/logs", Handler: httpinterface.NewLoadPlacementLogsHandler(loadPlacementLogsInterfaceSource{server: s})},
		{Pattern: "/api/loads/{loadID}/handoff", Handler: httpinterface.NewLoadHandoffHandler(loadHandoffInterfaceSource{server: s})},
		{Pattern: "/api/loads/{loadID}/vm-snapshots", Handler: httpinterface.NewLoadVMSnapshotHandler(loadVMSnapshotInterfaceSource{server: s})},
		{Pattern: "/api/loads/{loadID}/vm-snapshots/{snapshotName}", Handler: httpinterface.NewLoadVMSnapshotHandler(loadVMSnapshotInterfaceSource{server: s})},
		{Pattern: "/api/loads/{loadID}/grants", Handler: httpinterface.NewScopedAuthorizationHandler(scopedAuthorizationInterfaceSource{server: s}, "load")},
		{Pattern: "/api/loads/{loadID}/grants/", Handler: httpinterface.NewScopedAuthorizationHandler(scopedAuthorizationInterfaceSource{server: s}, "load")},
		{Pattern: "/api/loads/{loadID}/approvals", Handler: httpinterface.NewScopedAuthorizationHandler(scopedAuthorizationInterfaceSource{server: s}, "load")},
		{Pattern: "/api/loads/{loadID}/approvals/", Handler: httpinterface.NewScopedAuthorizationHandler(scopedAuthorizationInterfaceSource{server: s}, "load")},
		{Pattern: "/api/loads/{loadID}/desired", Handler: httpinterface.NewLoadRuntimeHandler(loadRuntimeInterfaceSource{server: s}, nil)},
		{Pattern: "/api/loads/{loadID}/placement", Handler: httpinterface.NewLoadPlacementHandler(loadPlacementInterfaceSource{server: s}, "placement", nil)},
		{Pattern: "/api/loads/{loadID}/placement/move", Handler: httpinterface.NewLoadPlacementHandler(loadPlacementInterfaceSource{server: s}, "move", nil)},
		{Pattern: "/api/loads/{loadID}/placement/dispatch", Handler: httpinterface.NewLoadPlacementHandler(loadPlacementInterfaceSource{server: s}, "dispatch", nil)},
		{Pattern: "/api/loads/{loadID}/placement/candidates", Handler: httpinterface.NewLoadPlacementHandler(loadPlacementInterfaceSource{server: s}, "candidates", nil)},
		{Pattern: "/api/loads/{loadID}/placement/failover", Handler: httpinterface.NewLoadPlacementHandler(loadPlacementInterfaceSource{server: s}, "failover", nil)},
		{Pattern: "/api/loads/{loadID}/observations", Handler: httpinterface.NewLoadPlacementHandler(loadPlacementInterfaceSource{server: s}, "observations", nil)},
		{Pattern: "/api/loads/{loadID}/replicas", Handler: httpinterface.NewLoadPlacementHandler(loadPlacementInterfaceSource{server: s}, "replicas", nil)},
		{Pattern: "/api/loads/", Handler: httpinterface.NewLoadSubtreeHandler(loadDetailInterfaceSource{server: s}, nil)},
		{Pattern: "/api/worker-handoffs", Handler: httpinterface.NewWorkerHandoffHandler(workerHandoffInterfaceSource{server: s})},
		{Pattern: "/api/worker-handoffs/", Handler: httpinterface.NewWorkerHandoffHandler(workerHandoffInterfaceSource{server: s})},
		{Pattern: "/api/applications", Handler: httpinterface.NewRetiredApplicationHandler()},
		{Pattern: "/api/applications/", Handler: httpinterface.NewRetiredApplicationHandler()},
		{Pattern: "/api/host-loads", Handler: httpinterface.NewHostLoadHandler(hostLoadInterfaceSource{server: s})},
		{Pattern: "/api/host-loads/", Handler: httpinterface.NewHostLoadHandler(hostLoadInterfaceSource{server: s})},
		{Pattern: "/api/pockets", Handler: httpinterface.NewPocketCollectionHandler(pocketInterfaceSource{server: s})},
		{Pattern: "/api/pockets/{pocketID}", Handler: httpinterface.NewPocketDetailHandler(pocketDetailInterfaceSource{server: s})},
		{Pattern: "/api/pockets/{pocketID}/loads", Handler: httpinterface.NewPocketSubresourceHandler(pocketSubresourceInterfaceSource{server: s}, "loads")},
		{Pattern: "/api/pockets/{pocketID}/items", Handler: httpinterface.NewPocketSubresourceHandler(pocketSubresourceInterfaceSource{server: s}, "items")},
		{Pattern: "/api/pockets/{pocketID}/items/{itemID}", Handler: httpinterface.NewPocketSubresourceHandler(pocketSubresourceInterfaceSource{server: s}, "item")},
		{Pattern: "/api/pockets/{pocketID}/items/{itemID}/actions", Handler: httpinterface.NewPocketItemActionHandler(pocketItemActionInterfaceSource{server: s}, "actions")},
		{Pattern: "/api/pockets/{pocketID}/items/{itemID}/organizer", Handler: httpinterface.NewPocketItemActionHandler(pocketItemActionInterfaceSource{server: s}, "organizer")},
		{Pattern: "/api/pockets/{pocketID}/items/{itemID}/organizer/{decision}", Handler: httpinterface.NewPocketItemActionHandler(pocketItemActionInterfaceSource{server: s}, "organizer-decision")},
		{Pattern: "/api/pockets/{pocketID}/grants", Handler: httpinterface.NewScopedAuthorizationHandler(scopedAuthorizationInterfaceSource{server: s}, "pocket")},
		{Pattern: "/api/pockets/{pocketID}/grants/", Handler: httpinterface.NewScopedAuthorizationHandler(scopedAuthorizationInterfaceSource{server: s}, "pocket")},
		{Pattern: "/api/pockets/{pocketID}/approvals", Handler: httpinterface.NewScopedAuthorizationHandler(scopedAuthorizationInterfaceSource{server: s}, "pocket")},
		{Pattern: "/api/pockets/{pocketID}/approvals/", Handler: httpinterface.NewScopedAuthorizationHandler(scopedAuthorizationInterfaceSource{server: s}, "pocket")},
		{Pattern: "/api/pockets/{pocketID}/{action}", Handler: httpinterface.NewPocketActionHandler(pocketActionInterfaceSource{server: s})},
		{Pattern: "/api/pockets/{pocketID}/route-leases", Handler: httpinterface.NewPocketRouteLeaseHandler(routeLeaseSource{server: s})},
		{Pattern: "/api/pockets/{pocketID}/route-leases/", Handler: httpinterface.NewPocketRouteLeaseHandler(routeLeaseSource{server: s})},
		{Pattern: "/api/engines", Handler: httpinterface.NewEngineInventoriesHandler(engineInventorySource{server: s})},
		{Pattern: "/api/engines/", Handler: httpinterface.NewEngineOperationHandler(engineOperationInterfaceSource{server: s})},
		{Pattern: "/api/engines/probe", Handler: httpinterface.NewEngineProbeHandler(engineInventorySource{server: s})},
	}
}

func (f serverInterfaceFacade) StorageRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/volumes", Handler: httpinterface.NewVolumeHandler(volumeInterfaceSource{server: s})},
		{Pattern: "/api/volumes/", Handler: httpinterface.NewVolumeHandler(volumeInterfaceSource{server: s})},
		{Pattern: "/api/disks", Handler: httpinterface.NewStorageDeviceHandler(storageDeviceInterfaceSource{server: s})},
		{Pattern: "/api/disks/", Handler: httpinterface.NewStorageDeviceHandler(storageDeviceInterfaceSource{server: s})},
		{Pattern: "/api/drives", Handler: httpinterface.NewStorageDeviceHandler(storageDeviceInterfaceSource{server: s})},
		{Pattern: "/api/drives/", Handler: httpinterface.NewStorageDeviceHandler(storageDeviceInterfaceSource{server: s})},
	}
}

func (f serverInterfaceFacade) ControlPlaneRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/identity", Handler: httpinterface.NewLocalPeerIdentityHandler(computerMonitorSource{server: s})},
		{Pattern: "/api/events", Handler: httpinterface.NewEventHandler(eventInterfaceSource{server: s})},
		{Pattern: "/api/nodes", Handler: httpinterface.NewNodeCollectionHandler(nodeCollectionInterfaceSource{server: s})},
		{Pattern: "/api/nodes/{nodeID}", Handler: httpinterface.NewNodeDetailHandler(nodeDetailInterfaceSource{server: s})},
		{Pattern: "/api/nodes/{nodeID}/endpoints", Handler: httpinterface.NewNodeEndpointsHandler(nodeEndpointInterfaceSource{server: s})},
		{Pattern: "/api/nodes/{nodeID}/endpoints/", Handler: httpinterface.NewNodeEndpointsHandler(nodeEndpointInterfaceSource{server: s})},
		{Pattern: "/api/nodes/{nodeID}/loads", Handler: httpinterface.NewNodeRuntimeHandler(nodeRuntimeInterfaceSource{server: s})},
		{Pattern: "/api/nodes/{nodeID}/route-leases", Handler: httpinterface.NewNodeRuntimeHandler(nodeRuntimeInterfaceSource{server: s})},
		{Pattern: "/api/nodes/{nodeID}/computer/guests/{guestID...}", Handler: httpinterface.NewGuestComputerHandler(guestComputerInterfaceSource{server: s})},
		{Pattern: "/api/computers", Handler: httpinterface.NewComputerMonitorHandler(computerMonitorSource{server: s})},
		{Pattern: "/api/entity", Handler: httpinterface.NewEntityHandler(entityInterfaceSource{server: s})},
		{Pattern: "/api/account-links", Handler: httpinterface.NewAccountLinksHandler(accountInterfaceSource{server: s})},
		{Pattern: "/api/account-links/", Handler: httpinterface.NewAccountLinksHandler(accountInterfaceSource{server: s})},
		{Pattern: "/api/quarantine", Handler: httpinterface.NewQuarantineHandler(quarantineInterfaceSource{server: s})},
		{Pattern: "/api/quarantine/", Handler: httpinterface.NewQuarantineHandler(quarantineInterfaceSource{server: s})},
		{Pattern: "/api/grants", Handler: httpinterface.NewGrantsHandler(grantInterfaceSource{server: s})},
		{Pattern: "/api/grants/", Handler: httpinterface.NewGrantsHandler(grantInterfaceSource{server: s})},
		{Pattern: "/api/routes", Handler: httpinterface.NewRoutesHandler(routeInterfaceSource{server: s})},
		{Pattern: "/api/routes/", Handler: httpinterface.NewRoutesHandler(routeInterfaceSource{server: s})},
		{Pattern: "/api/deliveries", Handler: httpinterface.NewDeliveriesHandler(deliveryInterfaceSource{server: s})},
		{Pattern: "/api/deliveries/", Handler: httpinterface.NewDeliveriesHandler(deliveryInterfaceSource{server: s})},
		{Pattern: "/api/canonical-events", Handler: httpinterface.NewEventHandler(eventInterfaceSource{server: s})},
		{Pattern: "/api/canonical-events/", Handler: httpinterface.NewEventHandler(eventInterfaceSource{server: s})},
		{Pattern: "/api/audit", Handler: httpinterface.NewAuditHandler(auditInterfaceSource{server: s})},
		{Pattern: "/api/replication/events", Handler: httpinterface.NewReplicationHandler(replicationInterfaceSource{server: s})},
		{Pattern: "/api/replication/peers", Handler: httpinterface.NewReplicationHandler(replicationInterfaceSource{server: s})},
		{Pattern: "/api/ingress", Handler: httpinterface.NewIngressHandler(ingressInterfaceSource{server: s})},
		{Pattern: "/ingress/", Handler: http.HandlerFunc(s.handleEntityIngressProxy)},
		{Pattern: "/api/pairing/tokens", Handler: httpinterface.NewPairingHandler(pairingInterfaceSource{server: s})},
		{Pattern: "/api/pairing/claim", Handler: httpinterface.NewPairingHandler(pairingInterfaceSource{server: s})},
		{Pattern: "/api/sync/events", Handler: httpinterface.NewReplicationHandler(replicationInterfaceSource{server: s})},
	}
}

func (f serverInterfaceFacade) RegistryRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/registry/services", Handler: httpinterface.NewRegistryServicesHandler(registryServicesSource{server: s})},
		{Pattern: "/api/registry/plugins", Handler: httpinterface.NewRegistryPluginHandler(registryPluginSource{server: s})},
		{Pattern: "/api/registry/plugins/", Handler: httpinterface.NewRegistryPluginHandler(registryPluginSource{server: s})},
		{Pattern: "/api/registry/composition", Handler: httpinterface.NewRegistryControlHandler(registryControlSource{server: s})},
		{Pattern: "/api/registry/observation-grants", Handler: httpinterface.NewRegistryControlHandler(registryControlSource{server: s})},
	}
}

func (f serverInterfaceFacade) DisplayRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/display/", Handler: httpinterface.NewDisplayHandler(displayInterfaceSource{server: s})},
	}
}

func (f serverInterfaceFacade) LinkRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/link/commands/poll", Handler: httpinterface.NewLinkCommandHandler(linkCommandInterfaceSource{server: s})},
		{Pattern: "/api/link/commands/results", Handler: httpinterface.NewLinkCommandHandler(linkCommandInterfaceSource{server: s})},
	}
}
