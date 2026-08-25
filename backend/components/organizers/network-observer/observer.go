// Package networkobserver is the standalone Network Observer Organizer
// Package. It performs declared HTTP health observations and returns only
// typed status, timing, and generic message data.
package networkobserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	networkprotocol "github.com/akive/xallet/backend/protocol/network"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/networkprobe"
)

const (
	DefaultPluginID      = "xallet.io/network-observer"
	DefaultPluginVersion = "0.1.0"
)

type HTTPClient = networkprobe.HTTPClient
type NativeHTTPClient = networkprobe.NativeHTTPClient

type Config struct {
	PluginID string
	Version  string
	Client   HTTPClient
	Now      func() time.Time
}

type Handler struct {
	config       Config
	networkProbe networkprobe.Probe
}

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	return Handler{config: config, networkProbe: networkprobe.New(networkprobe.Config{Client: config.Client, Now: config.Now})}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.handle(context.Background(), request)
}

func (h Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	return h.handle(ctx, request)
}

func (h Handler) handle(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Organizer Package %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("network Organizer supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "network Organizer is ready"})
	case pluginprotocol.OperationObserve:
		return h.probe(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported network Organizer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"network.probe"}, Permissions: []string{"network:observe"},
	}
}

func (h Handler) probe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if len(request.Intent) == 0 {
		return pluginprotocol.ErrorResponse(request, errors.New("network observation intent is required"))
	}
	var input networkprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("network observation intent is invalid"))
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	observed, err := h.networkProbe.Observe(ctx, input)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("network observation URL is invalid"))
	}
	payload, err := json.Marshal(observed)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{
		Status: status(observed.Healthy), Message: observed.Message, Payload: payload,
	})
}

func status(healthy bool) string {
	if healthy {
		return "healthy"
	}
	return "unhealthy"
}

func networkProbeMessage(healthy bool, statusCode int) string {
	if healthy {
		return "HTTP network probe passed"
	}
	return fmt.Sprintf("HTTP network probe returned %d", statusCode)
}
