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
	return []Route{{Pattern: "/v1/", Handler: facade.V1Handler()}}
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
