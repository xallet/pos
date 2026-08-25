// Package processobserver is the standalone Organizer Package that observes
// host process health without exposing a process listing.
package processobserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	processprotocol "github.com/akive/xallet/backend/protocol/process"
	"github.com/akive/xallet/backend/sdk/processprobe"
)

const (
	DefaultPluginID      = "xallet.io/process-observer"
	DefaultPluginVersion = "0.1.0"
)

type CommandRunner = processprobe.CommandRunner
type ExecCommandRunner = processprobe.ExecCommandRunner

type Config struct {
	PluginID string
	Version  string
	Runner   CommandRunner
	OS       string
}

type Handler struct {
	config Config
}

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if strings.TrimSpace(config.OS) == "" {
		config.OS = ""
	}
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Package %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindOrganizer {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("process observer supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "process observer is ready"})
	case pluginprotocol.OperationObserve:
		return h.observe(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported process observer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"computer.processes"}, Permissions: []string{"process"},
	}
}

func (h Handler) observe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	if !request.Deadline.IsZero() {
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
	} else {
		ctx, cancel = context.WithTimeout(ctx, 2*time.Second)
	}
	defer cancel()
	value := processprobe.New(processprobe.Config{Runner: h.config.Runner, OS: h.config.OS}).Observe(ctx)
	value.RequestID = requestID(request)
	return response(request, value)
}

func response(request pluginprotocol.Request, value processprotocol.Response) pluginprotocol.Response {
	payload, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("process observation response encoding failed"))
	}
	if !value.OK {
		return pluginprotocol.ErrorResponse(request, errors.New("process observation failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: value.Status, Payload: payload})
}

func requestID(request pluginprotocol.Request) string {
	if strings.TrimSpace(request.RequestID) != "" {
		return request.RequestID
	}
	return "process-observer"
}
