// Package httpinterface defines the public Interface Package contract for
// Xallet's HTTP surfaces. The kernel host supplies an authentication-aware
// facade; interface Packages do not receive databases, engines, or secrets.
package httpinterface

import "net/http"

// Plugin is a built-in or separately distributed presentation module.
type Plugin interface {
	Descriptor() Descriptor
	Routes(Facade) []Route
}

// Route is a public route contributed by an Interface Package. The kernel
// host registers it behind its HTTP, TLS, authentication, approval, audit,
// and CORS boundary.
type Route struct {
	Pattern string
	Handler http.Handler
}

type Descriptor struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Prefix  string `json:"prefix"`
}

// Facade is the only server capability made available to an HTTP interface.
type Facade interface {
	V1Handler() http.Handler
	LegacyRoutes() []Route
	RegistryRoutes() []Route
	ControlPlaneRoutes() []Route
	RuntimeRoutes() []Route
	StorageRoutes() []Route
	DisplayRoutes() []Route
	LinkRoutes() []Route
}

type v1Plugin struct{}

func NewV1Plugin() Plugin { return v1Plugin{} }

func (v1Plugin) Descriptor() Descriptor {
	return Descriptor{ID: "xallet-api-v1", Version: "1.0.0", Prefix: "/v1"}
}

func (v1Plugin) Routes(facade Facade) []Route {
	if facade == nil {
		return nil
	}
	return []Route{{Pattern: "/v1/", Handler: NewV1Handler(facade)}}
}

type legacyPlugin struct{}

func NewLegacyPlugin() Plugin { return legacyPlugin{} }

func (legacyPlugin) Descriptor() Descriptor {
	return Descriptor{ID: "xallet-api-legacy", Version: "1.0.0", Prefix: "/api"}
}

func (legacyPlugin) Routes(facade Facade) []Route {
	if facade == nil {
		return nil
	}
	return facade.LegacyRoutes()
}

type registryPlugin struct{}

// NewRegistryPlugin creates the independently selectable registry and
// composition Interface Package. Registry routes cross the host facade; the
// interface does not receive the catalog, database, or plugin implementations.
func NewRegistryPlugin() Plugin { return registryPlugin{} }

func (registryPlugin) Descriptor() Descriptor {
	return Descriptor{ID: "xallet-api-registry", Version: "1.0.0", Prefix: "/api/registry"}
}

func (registryPlugin) Routes(facade Facade) []Route {
	if facade == nil {
		return nil
	}
	return facade.RegistryRoutes()
}

type controlPlanePlugin struct{}

// NewControlPlanePlugin creates the independently selectable Entity control
// plane Interface Package. It crosses the host facade for identity, node,
// account, routing, event, and replication operations without direct access
// to kernel state or provider implementations.
func NewControlPlanePlugin() Plugin { return controlPlanePlugin{} }

func (controlPlanePlugin) Descriptor() Descriptor {
	return Descriptor{ID: "xallet-api-control", Version: "1.0.0", Prefix: "/api"}
}

func (controlPlanePlugin) Routes(facade Facade) []Route {
	if facade == nil {
		return nil
	}
	return facade.ControlPlaneRoutes()
}

type runtimePlugin struct{}

// NewRuntimePlugin creates the independently selectable runtime and workload
// Interface Package. It crosses the host facade for inventory, placement,
// Pocket, Load, Worker handoff, and engine operations without direct access
// to runtime state or provider implementations.
func NewRuntimePlugin() Plugin { return runtimePlugin{} }

func (runtimePlugin) Descriptor() Descriptor {
	return Descriptor{ID: "xallet-api-runtime", Version: "1.0.0", Prefix: "/api"}
}

func (runtimePlugin) Routes(facade Facade) []Route {
	if facade == nil {
		return nil
	}
	return facade.RuntimeRoutes()
}

type storagePlugin struct{}

// NewStoragePlugin creates the independently selectable storage Interface
// Package. It crosses the host facade for managed volumes, virtual disks, and
// provider drives without direct access to storage engines or kernel state.
func NewStoragePlugin() Plugin { return storagePlugin{} }

func (storagePlugin) Descriptor() Descriptor {
	return Descriptor{ID: "xallet-api-storage", Version: "1.0.0", Prefix: "/api"}
}

func (storagePlugin) Routes(facade Facade) []Route {
	if facade == nil {
		return nil
	}
	return facade.StorageRoutes()
}

type displayPlugin struct{}

// NewDisplayPlugin creates the independently selectable display-control
// Interface Package. Its routes still cross the host facade, so the display
// interface receives no kernel database or provider implementation directly.
func NewDisplayPlugin() Plugin { return displayPlugin{} }

func (displayPlugin) Descriptor() Descriptor {
	return Descriptor{ID: "xallet-api-display", Version: "1.0.0", Prefix: "/api/display"}
}

func (displayPlugin) Routes(facade Facade) []Route {
	if facade == nil {
		return nil
	}
	return facade.DisplayRoutes()
}

type linkPlugin struct{}

// NewLinkPlugin creates the independently selectable browser/mobile Link
// Interface Package. Link routes still cross the host facade, so the
// interface receives no kernel database or provider implementation directly.
func NewLinkPlugin() Plugin { return linkPlugin{} }

func (linkPlugin) Descriptor() Descriptor {
	return Descriptor{ID: "xallet-api-link", Version: "1.0.0", Prefix: "/api/browser"}
}

func (linkPlugin) Routes(facade Facade) []Route {
	if facade == nil {
		return nil
	}
	return facade.LinkRoutes()
}
