// Package filesystemobserver is the standalone filesystem Observer Organizer
// Package. It reports only aggregate usage for an authorized host path.
package filesystemobserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/filesystemprobe"
)

const (
	DefaultPluginID      = "xallet.io/filesystem-observer"
	DefaultPluginVersion = "0.1.0"
)

type UsageObserver interface {
	Usage(context.Context, string) (int64, bool)
}

type NativeUsageObserver struct{}

func (NativeUsageObserver) Usage(_ context.Context, path string) (int64, bool) {
	return filesystemprobe.DirectoryUsageBytes(path)
}

type Config struct {
	PluginID string
	Version  string
	Observer UsageObserver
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
	if config.Observer == nil {
		config.Observer = NativeUsageObserver{}
	}
	return Handler{config: config}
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("filesystem Organizer supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "filesystem Organizer is ready"})
	case pluginprotocol.OperationObserve:
		return h.observe(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported filesystem Organizer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"filesystem.usage"}, Permissions: []string{"filesystem:observe"},
	}
}

func (h Handler) observe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if len(request.Intent) == 0 {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem observation intent is required"))
	}
	var input filesystemprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem observation intent is invalid"))
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	used, available := h.config.Observer.Usage(ctx, input.Path)
	response := filesystemprotocol.Response{
		Protocol: filesystemprotocol.Version, RequestID: input.RequestID, OK: true,
		UsedBytes: used, Available: available, ObservedAt: time.Now().UTC(),
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("encode filesystem observation response"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: status(available), Message: "filesystem usage observed", Payload: payload})
}

func status(available bool) string {
	if available {
		return "ready"
	}
	return "unavailable"
}
