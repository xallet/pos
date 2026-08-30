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

type serverInterfaceFacade struct{ server *Server }

func (f serverInterfaceFacade) V1Handler() http.Handler {
	// V1 route ownership lives in backend/interfaces/http. This fallback keeps
	// the facade contract safe for optional hosts that expose no V1 sources.
	return http.NotFoundHandler()
}

func (f serverInterfaceFacade) LegacyRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/discovery", Handler: http.HandlerFunc(s.handleDiscovery)},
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
		{Pattern: "/api/adapters/", Handler: http.HandlerFunc(s.handleAdapter)},
		{Pattern: "/api/loads", Handler: http.HandlerFunc(s.handleLoads)},
		{Pattern: "/api/loads/exec", Handler: http.HandlerFunc(s.handleRemoteLoadExec)},
		{Pattern: "/api/loads/", Handler: http.HandlerFunc(s.handleLoad)},
		{Pattern: "/api/worker-handoffs", Handler: http.HandlerFunc(s.handleRemoteWorkerHandoffCommand)},
		{Pattern: "/api/worker-handoffs/", Handler: http.HandlerFunc(s.handleWorkerHandoffActivation)},
		{Pattern: "/api/applications", Handler: http.HandlerFunc(s.handleRetiredApplicationAPI)},
		{Pattern: "/api/applications/", Handler: http.HandlerFunc(s.handleRetiredApplicationAPI)},
		{Pattern: "/api/host-loads", Handler: http.HandlerFunc(s.handleHostLoads)},
		{Pattern: "/api/host-loads/", Handler: http.HandlerFunc(s.handleHostLoads)},
		{Pattern: "/api/pockets", Handler: http.HandlerFunc(s.handlePockets)},
		{Pattern: "/api/pockets/", Handler: http.HandlerFunc(s.handlePocket)},
		{Pattern: "/api/engines", Handler: httpinterface.NewEngineInventoriesHandler(engineInventorySource{server: s})},
		{Pattern: "/api/engines/", Handler: http.HandlerFunc(s.handleEngineOperation)},
		{Pattern: "/api/engines/probe", Handler: httpinterface.NewEngineProbeHandler(engineInventorySource{server: s})},
	}
}

func (f serverInterfaceFacade) StorageRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/volumes", Handler: http.HandlerFunc(s.handleVolumes)},
		{Pattern: "/api/volumes/", Handler: http.HandlerFunc(s.handleVolume)},
		{Pattern: "/api/disks", Handler: http.HandlerFunc(s.handleDisks)},
		{Pattern: "/api/disks/", Handler: http.HandlerFunc(s.handleDisk)},
		{Pattern: "/api/drives", Handler: http.HandlerFunc(s.handleDrives)},
		{Pattern: "/api/drives/", Handler: http.HandlerFunc(s.handleDrive)},
	}
}

func (f serverInterfaceFacade) ControlPlaneRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/identity", Handler: httpinterface.NewLocalPeerIdentityHandler(computerMonitorSource{server: s})},
		{Pattern: "/api/events", Handler: http.HandlerFunc(s.handleEvents)},
		{Pattern: "/api/nodes", Handler: http.HandlerFunc(s.handleNodes)},
		{Pattern: "/api/nodes/", Handler: http.HandlerFunc(s.handleNode)},
		{Pattern: "/api/computers", Handler: httpinterface.NewComputerMonitorHandler(computerMonitorSource{server: s})},
		{Pattern: "/api/entity", Handler: http.HandlerFunc(s.handleEntity)},
		{Pattern: "/api/account-links", Handler: http.HandlerFunc(s.handleAccountLinks)},
		{Pattern: "/api/account-links/", Handler: http.HandlerFunc(s.handleAccountLinks)},
		{Pattern: "/api/quarantine", Handler: http.HandlerFunc(s.handleQuarantine)},
		{Pattern: "/api/quarantine/", Handler: http.HandlerFunc(s.handleQuarantine)},
		{Pattern: "/api/grants", Handler: http.HandlerFunc(s.handleGrants)},
		{Pattern: "/api/grants/", Handler: http.HandlerFunc(s.handleGrants)},
		{Pattern: "/api/routes", Handler: http.HandlerFunc(s.handleRoutes)},
		{Pattern: "/api/routes/", Handler: http.HandlerFunc(s.handleRoutes)},
		{Pattern: "/api/deliveries", Handler: http.HandlerFunc(s.handleDeliveries)},
		{Pattern: "/api/deliveries/", Handler: http.HandlerFunc(s.handleDeliveries)},
		{Pattern: "/api/canonical-events", Handler: http.HandlerFunc(s.handleCanonicalEvents)},
		{Pattern: "/api/canonical-events/", Handler: http.HandlerFunc(s.handleCanonicalEvents)},
		{Pattern: "/api/audit", Handler: http.HandlerFunc(s.handleAudit)},
		{Pattern: "/api/replication/events", Handler: http.HandlerFunc(s.handleReplication)},
		{Pattern: "/api/replication/peers", Handler: http.HandlerFunc(s.handleReplicationPeers)},
		{Pattern: "/api/ingress", Handler: http.HandlerFunc(s.handleEntityIngresses)},
		{Pattern: "/ingress/", Handler: http.HandlerFunc(s.handleEntityIngressProxy)},
		{Pattern: "/api/pairing/tokens", Handler: http.HandlerFunc(s.handlePairingTokens)},
		{Pattern: "/api/pairing/claim", Handler: http.HandlerFunc(s.handlePairingClaim)},
		{Pattern: "/api/sync/events", Handler: http.HandlerFunc(s.handleSyncEvents)},
	}
}

func (f serverInterfaceFacade) RegistryRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/registry/services", Handler: httpinterface.NewRegistryServicesHandler(registryServicesSource{server: s})},
		{Pattern: "/api/registry/plugins", Handler: http.HandlerFunc(s.handleRegistryPlugins)},
		{Pattern: "/api/registry/plugins/", Handler: http.HandlerFunc(s.handleRegistryPlugins)},
		{Pattern: "/api/registry/composition", Handler: http.HandlerFunc(s.handleRegistryComposition)},
		{Pattern: "/api/registry/observation-grants", Handler: http.HandlerFunc(s.handleRegistryObservationGrants)},
	}
}

func (f serverInterfaceFacade) DisplayRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/display/surfaces", Handler: http.HandlerFunc(s.handleDisplaySurfaces)},
		{Pattern: "/api/display/capabilities", Handler: http.HandlerFunc(s.handleDisplayCapabilities)},
		{Pattern: "/api/display/surfaces/", Handler: http.HandlerFunc(s.handleDisplaySurface)},
		{Pattern: "/api/display/artifacts/", Handler: http.HandlerFunc(s.handleDisplayArtifact)},
		{Pattern: "/api/display/viewers", Handler: http.HandlerFunc(s.handleDisplayViewers)},
		{Pattern: "/api/display/viewers/", Handler: http.HandlerFunc(s.handleDisplayViewer)},
		{Pattern: "/api/display/sessions", Handler: http.HandlerFunc(s.handleOCIDisplaySessions)},
		{Pattern: "/api/display/sessions/", Handler: http.HandlerFunc(s.handleOCIDisplaySession)},
	}
}

func (f serverInterfaceFacade) LinkRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/link/commands/poll", Handler: http.HandlerFunc(s.handleLinkCommandPoll)},
		{Pattern: "/api/link/commands/results", Handler: http.HandlerFunc(s.handleLinkCommandResult)},
	}
}
