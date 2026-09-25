package runtime

import (
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

// InterfacePlugin and its route/facade contracts are public Interface Package
// types. Runtime aliases retain the host-facing API while keeping presentation
// mechanics outside the Kernel runtime package.
type InterfacePlugin = httpinterface.Plugin
type InterfaceRoute = httpinterface.Route
type InterfacePluginDescriptor = httpinterface.Descriptor
type InterfaceFacade = httpinterface.Facade

func NewV1InterfacePlugin() InterfacePlugin { return httpinterface.NewV1Plugin() }

type serverInterfaceFacade struct{ server *Server }

func (f serverInterfaceFacade) V1Handler() http.Handler {
	// V1 route ownership lives in backend/interfaces/http. This fallback keeps
	// the facade contract safe for optional hosts that expose no V1 sources.
	return http.NotFoundHandler()
}
