// Package shellorganizer is the standalone Organizer Package for host shell
// command probes.
package shellorganizer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	shellprotocol "github.com/akive/xallet/backend/protocol/shell"
	"github.com/akive/xallet/backend/sdk/shellprobe"
)

const (
	DefaultPluginID      = "xallet.io/shell-organizer"
	DefaultPluginVersion = "0.1.0"
)

type CommandRunner = shellprobe.CommandRunner
type ExecCommandRunner = shellprobe.ExecCommandRunner

type Config struct {
	PluginID string
	Version  string
	Runner   CommandRunner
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("shell Organizer supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "shell Organizer is ready"})
	case pluginprotocol.OperationObserve:
		return h.probe(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported shell Organizer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"shell.probe"},
		Permissions:  []string{"process", "filesystem:project"},
	}
}

func (h Handler) probe(probeContext context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	var probe shellprotocol.Request
	if err := decodeIntent(request, &probe); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if err := probe.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if probeContext == nil {
		probeContext = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		probeContext, cancel = context.WithDeadline(probeContext, request.Deadline)
		defer cancel()
	}
	response, err := shellprobe.New(shellprobe.Config{Runner: h.config.Runner}).Observe(probeContext, probe, nil)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	payload, marshalErr := encodeResponse(response)
	if marshalErr != nil {
		return pluginprotocol.ErrorResponse(request, marshalErr)
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: status(response.Healthy), Message: response.Message, Payload: payload})
}

func status(healthy bool) string {
	if healthy {
		return "healthy"
	}
	return "unhealthy"
}

func decodeIntent(request pluginprotocol.Request, target *shellprotocol.Request) error {
	if len(request.Intent) == 0 {
		return errors.New("shell probe intent is required")
	}
	if err := jsonUnmarshal(request.Intent, target); err != nil {
		return fmt.Errorf("decode shell probe request: %w", err)
	}
	return nil
}

// Small indirection keeps the Package handler easy to test and avoids making
// JSON details part of the command runner boundary.
var jsonUnmarshal = func(data []byte, target interface{}) error {
	return json.Unmarshal(data, target)
}

func encodeResponse(response shellprotocol.Response) ([]byte, error) {
	return json.Marshal(response)
}
