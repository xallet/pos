// Package hostbroker is the standalone Organizer Package that enforces
// identity-bound operating-system capabilities before a Worker Package may
// perform a native action. xalletd owns policy; this Package owns the final
// local enforcement boundary.
package hostbroker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const (
	DefaultPluginID      = "xallet.io/host-broker"
	DefaultPluginVersion = "0.1.0"
)

// Enforcer is the platform seam for macOS, Linux, and Windows. This first
// capability is process spawning; later implementations can bind file,
// network, display, and peripheral capabilities without changing xalletd.
type Enforcer interface {
	Enforce(context.Context, hostprotocol.EnforcementRequest) hostprotocol.EnforcementDecision
}

type ProcessInspection struct {
	Allowed bool
	Code    string
	Reason  string
}

type ProcessInspector interface {
	InspectProcess(context.Context, hostprotocol.ProcessIntent) ProcessInspection
}

type LocalEnforcer struct {
	Inspector ProcessInspector
}

func (enforcer LocalEnforcer) Enforce(ctx context.Context, request hostprotocol.EnforcementRequest) hostprotocol.EnforcementDecision {
	now := time.Now().UTC()
	inspector := enforcer.Inspector
	if inspector == nil {
		inspector = platformProcessInspector{}
	}
	inspection := inspector.InspectProcess(ctx, *request.Process)
	decision := hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Capability: request.Capability,
		Allowed: inspection.Allowed, Code: inspection.Code, Reason: inspection.Reason, EnforcedAt: now,
	}
	if !inspection.Allowed {
		return decision
	}
	permit, err := hostprotocol.NewCapabilityPermit(request, now, 30*time.Second)
	if err != nil {
		decision.Allowed = false
		decision.Code = "host.process.invalid"
		decision.Reason = "Host process intent could not be permitted"
		return decision
	}
	decision.Permit = &permit
	return decision
}

type Config struct {
	PluginID string
	Version  string
	Enforcer Enforcer
}

type Handler struct{ config Config }

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if config.Enforcer == nil {
		config.Enforcer = LocalEnforcer{}
	}
	return Handler{config: config}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

func (h Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Host broker %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Host broker supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "Host capability broker is ready"})
	case pluginprotocol.OperationApply:
		return h.enforce(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported Host broker operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityHealth},
		Provides:     []string{"host.capability.enforce", string(hostprotocol.CapabilityProcessSpawn)},
		Permissions:  []string{"process"},
	}
}

func (h Handler) enforce(ctx context.Context, pluginRequest pluginprotocol.Request) pluginprotocol.Response {
	var request hostprotocol.EnforcementRequest
	decoder := json.NewDecoder(strings.NewReader(string(pluginRequest.Intent)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return pluginprotocol.ErrorResponse(pluginRequest, errors.New("Host capability request is invalid"))
	}
	if err := request.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(pluginRequest, err)
	}
	decision := h.config.Enforcer.Enforce(ctx, request)
	if err := decision.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(pluginRequest, errors.New("Host capability decision is invalid"))
	}
	payload, err := json.Marshal(decision)
	if err != nil {
		return pluginprotocol.ErrorResponse(pluginRequest, errors.New("Host capability decision encoding failed"))
	}
	status := "denied"
	if decision.Allowed {
		status = "allowed"
	}
	return pluginprotocol.NewResponse(pluginRequest, pluginprotocol.Result{
		Status: status, Message: decision.Reason, Payload: payload,
	})
}
