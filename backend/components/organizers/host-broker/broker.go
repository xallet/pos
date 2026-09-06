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

// Enforcer is the platform seam for macOS, Linux, and Windows. Every native
// capability is inspected here after kernel authorization and immediately
// before the consuming Package receives its short-lived permit.
type Enforcer interface {
	Enforce(context.Context, hostprotocol.EnforcementRequest) hostprotocol.EnforcementDecision
}

type ProcessInspection struct {
	Allowed       bool
	Code          string
	Reason        string
	NativeTarget  string
	NativeWorkDir string
	Enforcement   hostprotocol.ProcessEnforcement
}

type ProcessInspector interface {
	InspectProcess(context.Context, hostprotocol.ProcessIntent) ProcessInspection
}

type LocalEnforcer struct {
	Inspector               ProcessInspector
	RequireProcessIsolation bool
}

func (enforcer LocalEnforcer) Enforce(ctx context.Context, request hostprotocol.EnforcementRequest) hostprotocol.EnforcementDecision {
	now := time.Now().UTC()
	inspection := enforcer.inspect(ctx, request)
	decision := hostprotocol.EnforcementDecision{
		Protocol: hostprotocol.Version, RequestID: request.RequestID, Capability: request.Capability,
		Allowed: inspection.Allowed, Code: inspection.Code, Reason: inspection.Reason, EnforcedAt: now,
	}
	if !inspection.Allowed {
		return decision
	}
	if request.Capability == hostprotocol.CapabilityProcessSpawn &&
		enforcer.RequireProcessIsolation &&
		inspection.Enforcement.Mode != hostprotocol.ProcessEnforcementOSSandbox {
		decision.Allowed = false
		decision.Code = "host.process.isolation_unavailable"
		decision.Reason = "Host policy requires an available OS process containment boundary"
		return decision
	}
	permit, err := hostprotocol.NewCapabilityPermit(request, now, 30*time.Second)
	if err != nil {
		decision.Allowed = false
		decision.Code = "host.capability.invalid"
		decision.Reason = "Host capability intent could not be permitted"
		return decision
	}
	permit.NativeTarget = inspection.NativeTarget
	permit.NativeWorkDir = inspection.NativeWorkDir
	if request.Capability == hostprotocol.CapabilityProcessSpawn {
		enforcement := inspection.Enforcement
		if enforcement.Mode == "" {
			enforcement = hostprotocol.ProcessEnforcement{
				Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: "unknown", Mechanism: "legacy-inspector",
			}
		}
		permit.ProcessEnforcement = &enforcement
	}
	decision.Permit = &permit
	return decision
}

func (enforcer LocalEnforcer) inspect(ctx context.Context, request hostprotocol.EnforcementRequest) ProcessInspection {
	switch request.Capability {
	case hostprotocol.CapabilityProcessSpawn:
		inspector := enforcer.Inspector
		if inspector == nil {
			inspector = platformProcessInspector{}
		}
		return inspector.InspectProcess(ctx, *request.Process)
	case hostprotocol.CapabilityFilesystemRead, hostprotocol.CapabilityFilesystemWrite:
		return inspectFilesystemIntent(*request.Filesystem)
	case hostprotocol.CapabilityNetworkConnect, hostprotocol.CapabilityNetworkListen:
		return inspectNetworkIntent(*request.Network)
	case hostprotocol.CapabilityDisplayCapture, hostprotocol.CapabilityDisplayInput,
		hostprotocol.CapabilityDisplayRecord, hostprotocol.CapabilityDisplayPermission:
		return inspectDisplayIntent(*request.Display)
	case hostprotocol.CapabilityPeripheralObserve, hostprotocol.CapabilityPeripheralAccess:
		return inspectPeripheralIntent(*request.Peripheral)
	default:
		return ProcessInspection{Code: "host.capability.unsupported", Reason: "Host capability is not supported"}
	}
}

type Config struct {
	PluginID                string
	Version                 string
	Enforcer                Enforcer
	RequireProcessIsolation bool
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
		config.Enforcer = LocalEnforcer{RequireProcessIsolation: config.RequireProcessIsolation}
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
		Provides: []string{
			"host.capability.enforce",
			string(hostprotocol.CapabilityProcessSpawn),
			string(hostprotocol.CapabilityFilesystemRead), string(hostprotocol.CapabilityFilesystemWrite),
			string(hostprotocol.CapabilityNetworkConnect), string(hostprotocol.CapabilityNetworkListen),
			string(hostprotocol.CapabilityDisplayCapture), string(hostprotocol.CapabilityDisplayInput),
			string(hostprotocol.CapabilityDisplayRecord), string(hostprotocol.CapabilityDisplayPermission),
			string(hostprotocol.CapabilityPeripheralObserve), string(hostprotocol.CapabilityPeripheralAccess),
		},
		Permissions: []string{"process", "filesystem", "network", "display", "peripheral"},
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
