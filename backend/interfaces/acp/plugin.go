// Package acp owns ACP's Xallet Package boundary. The command under
// backend/cmd/xallet-package-acp only selects a process mode and wires streams;
// descriptor, protocol validation, and ACP lifecycle handling live here.
package acp

import (
	"fmt"
	"io"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const (
	PluginID      = "xallet.io/acp"
	PluginVersion = "0.1.0"
)

// Descriptor returns the ACP Interface Package descriptor. "worker" is the
// Package role because ACP performs active agent-session work; "interface" is
// the protocol invocation kind and does not add a fifth Package role.
func Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID:       PluginID,
		Version:  PluginVersion,
		Protocol: pluginprotocol.Version,
		Roles:    []string{"worker"},
		Kinds:    []pluginprotocol.Kind{pluginprotocol.KindInterface},
		Surfaces: []pluginprotocol.Surface{
			pluginprotocol.SurfaceInterface,
			pluginprotocol.SurfaceEventSource,
			pluginprotocol.SurfaceEventConsumer,
			pluginprotocol.SurfaceTransport,
		},
		SecretRefs: []packageprotocol.SecretReference{
			{Name: "XALLET_ACP_EVENT_SINK_TOKEN", Capability: "event-source"},
			{Name: "XALLET_ACP_ROUTER_CONFIG", Capability: "transport"},
		},
		Capabilities: []string{
			string(pluginprotocol.CapabilityValidate),
			string(pluginprotocol.CapabilityPlan),
			string(pluginprotocol.CapabilityApply),
			string(pluginprotocol.CapabilityObserve),
			string(pluginprotocol.CapabilityRemove),
			string(pluginprotocol.CapabilityHealth),
		},
	}
}

// HandlePluginRequest handles the xallet.plugin.v1 lifecycle boundary for the
// ACP Interface Package. Durable sessions, grants, approvals, and audit stay
// in the kernel; ACP only owns protocol and transport mechanics.
func HandlePluginRequest(request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, Descriptor())
	}
	if request.Plugin != PluginID {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported plugin %q", request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindInterface {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("ACP Package supports interface integrations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationValidate,
		pluginprotocol.OperationPlan,
		pluginprotocol.OperationApply,
		pluginprotocol.OperationObserve,
		pluginprotocol.OperationRemove,
		pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{
			Status:  "accepted",
			Message: "ACP Interface Package provides bridge and router transport helpers; Xallet core owns session, grants, approvals, and audit",
		})
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported ACP plugin operation %q", request.Operation))
	}
}

// ServePlugin runs the ACP Package's one-request plugin protocol process.
func ServePlugin(in io.Reader, out io.Writer) error {
	return pluginprotocol.Serve(in, out, HandlePluginRequest)
}
