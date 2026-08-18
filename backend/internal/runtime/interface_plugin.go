package runtime

import "net/http"

// InterfacePlugin is a built-in or separately distributed presentation module.
// It is intentionally separate from provider Plugins: it may expose a stable
// client contract, but it never receives raw engines, databases, or secrets.
type InterfacePlugin interface {
	Descriptor() InterfacePluginDescriptor
	Routes(InterfaceFacade) []InterfaceRoute
}

// InterfaceRoute is a public route contributed by an interface plugin. Core
// registers the route itself, so every interface stays behind the same HTTP,
// TLS, authentication, approval, audit, and CORS boundary.
type InterfaceRoute struct {
	Pattern string
	Handler http.Handler
}

type InterfacePluginDescriptor struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Prefix  string `json:"prefix"`
}

// InterfaceFacade is the only server capability made available to interface
// plugins. The concrete facade owns authentication-aware product projections
// and action dispatch; it does not expose runtime internals.
type InterfaceFacade interface {
	V1Handler() http.Handler
	LegacyRoutes() []InterfaceRoute
}

type v1InterfacePlugin struct{}

func NewV1InterfacePlugin() InterfacePlugin { return v1InterfacePlugin{} }

func (v1InterfacePlugin) Descriptor() InterfacePluginDescriptor {
	return InterfacePluginDescriptor{ID: "xallet-api-v1", Version: "1.0.0", Prefix: "/v1"}
}

func (v1InterfacePlugin) Routes(facade InterfaceFacade) []InterfaceRoute {
	if facade == nil {
		return nil
	}
	return []InterfaceRoute{{Pattern: "/v1/", Handler: facade.V1Handler()}}
}

// legacyAPIInterfacePlugin owns the compatibility surface previously mounted
// directly by xalletd. It remains enabled by default so existing clients keep
// working, but a host can omit it and expose only a newer interface plugin.
type legacyAPIInterfacePlugin struct{}

func NewLegacyAPIPlugin() InterfacePlugin { return legacyAPIInterfacePlugin{} }

func (legacyAPIInterfacePlugin) Descriptor() InterfacePluginDescriptor {
	return InterfacePluginDescriptor{ID: "xallet-api-legacy", Version: "1.0.0", Prefix: "/api"}
}

func (legacyAPIInterfacePlugin) Routes(facade InterfaceFacade) []InterfaceRoute {
	if facade == nil {
		return nil
	}
	return facade.LegacyRoutes()
}

type serverInterfaceFacade struct{ server *Server }

func (f serverInterfaceFacade) V1Handler() http.Handler {
	return http.HandlerFunc(f.server.handleV1)
}

func (f serverInterfaceFacade) LegacyRoutes() []InterfaceRoute {
	s := f.server
	return []InterfaceRoute{
		{Pattern: "/api/discovery", Handler: http.HandlerFunc(s.handleDiscovery)},
		{Pattern: "/api/identity", Handler: http.HandlerFunc(s.handleIdentity)},
		{Pattern: "/api/hosts", Handler: http.HandlerFunc(s.handleHosts)},
		{Pattern: "/api/catalog", Handler: http.HandlerFunc(s.handleCatalog)},
		{Pattern: "/api/registry/services", Handler: http.HandlerFunc(s.handleRegistryServices)},
		{Pattern: "/api/registry/plugins", Handler: http.HandlerFunc(s.handleRegistryPlugins)},
		{Pattern: "/api/events", Handler: http.HandlerFunc(s.handleEvents)},
		{Pattern: "/api/nodes", Handler: http.HandlerFunc(s.handleNodes)},
		{Pattern: "/api/nodes/", Handler: http.HandlerFunc(s.handleNode)},
		{Pattern: "/api/computers", Handler: http.HandlerFunc(s.handleComputers)},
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
		{Pattern: "/api/inventories", Handler: http.HandlerFunc(s.handleRuntimeInventories)},
		{Pattern: "/api/inventories/local", Handler: http.HandlerFunc(s.handleLocalRuntimeInventory)},
		{Pattern: "/api/runtime/providers", Handler: http.HandlerFunc(s.handleRuntimeProviders)},
		{Pattern: "/api/route-leases", Handler: http.HandlerFunc(s.handleRouteLeases)},
		{Pattern: "/api/route-leases/", Handler: http.HandlerFunc(s.handleRouteLeases)},
		{Pattern: "/api/ingress", Handler: http.HandlerFunc(s.handleEntityIngresses)},
		{Pattern: "/ingress/", Handler: http.HandlerFunc(s.handleEntityIngressProxy)},
		{Pattern: "/api/pairing/tokens", Handler: http.HandlerFunc(s.handlePairingTokens)},
		{Pattern: "/api/pairing/claim", Handler: http.HandlerFunc(s.handlePairingClaim)},
		{Pattern: "/api/sync/events", Handler: http.HandlerFunc(s.handleSyncEvents)},
		{Pattern: "/api/browser/inbox/poll", Handler: http.HandlerFunc(s.handleBrowserInboxPoll)},
		{Pattern: "/api/browser/inbox/results", Handler: http.HandlerFunc(s.handleBrowserInboxResult)},
		{Pattern: "/api/adapters/", Handler: http.HandlerFunc(s.handleAdapter)},
		{Pattern: "/api/loads", Handler: http.HandlerFunc(s.handleLoads)},
		{Pattern: "/api/loads/", Handler: http.HandlerFunc(s.handleLoad)},
		{Pattern: "/api/applications", Handler: http.HandlerFunc(s.handleRetiredApplicationAPI)},
		{Pattern: "/api/applications/", Handler: http.HandlerFunc(s.handleRetiredApplicationAPI)},
		{Pattern: "/api/host-loads", Handler: http.HandlerFunc(s.handleHostLoads)},
		{Pattern: "/api/host-loads/", Handler: http.HandlerFunc(s.handleHostLoads)},
		{Pattern: "/api/pockets", Handler: http.HandlerFunc(s.handlePockets)},
		{Pattern: "/api/pockets/", Handler: http.HandlerFunc(s.handlePocket)},
		{Pattern: "/api/engines", Handler: http.HandlerFunc(s.handleEngines)},
		{Pattern: "/api/engines/", Handler: http.HandlerFunc(s.handleEngineOperation)},
		{Pattern: "/api/engines/probe", Handler: http.HandlerFunc(s.handleEngineProbe)},
		{Pattern: "/api/volumes", Handler: http.HandlerFunc(s.handleVolumes)},
		{Pattern: "/api/volumes/", Handler: http.HandlerFunc(s.handleVolume)},
		{Pattern: "/api/disks", Handler: http.HandlerFunc(s.handleDisks)},
		{Pattern: "/api/disks/", Handler: http.HandlerFunc(s.handleDisk)},
		{Pattern: "/api/drives", Handler: http.HandlerFunc(s.handleDrives)},
		{Pattern: "/api/drives/", Handler: http.HandlerFunc(s.handleDrive)},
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
