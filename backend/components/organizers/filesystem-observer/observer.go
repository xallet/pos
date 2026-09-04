// Package filesystemobserver is the standalone filesystem Observer Organizer
// Package. It reports only aggregate usage for an authorized host path.
package filesystemobserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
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
	PluginID              string
	Version               string
	Observer              UsageObserver
	SystemVolumeAvailable func(context.Context) bool
	SystemVolumeCapacity  func(context.Context) (filesystemprobe.VolumeCapacity, bool)
	ObservedAt            func() time.Time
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
	if config.SystemVolumeAvailable == nil && config.SystemVolumeCapacity == nil {
		config.SystemVolumeCapacity = func(context.Context) (filesystemprobe.VolumeCapacity, bool) {
			return filesystemprobe.VolumeCapacityBytes(systemVolumeRoot())
		}
	}
	if config.SystemVolumeAvailable == nil {
		config.SystemVolumeAvailable = func(probeContext context.Context) bool {
			if config.SystemVolumeCapacity != nil {
				_, available := config.SystemVolumeCapacity(probeContext)
				return available
			}
			_, statErr := os.Stat(systemVolumeRoot())
			return statErr == nil
		}
	}
	if config.ObservedAt == nil {
		config.ObservedAt = func() time.Time { return time.Now().UTC() }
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
		Provides:     []string{"filesystem.usage", "packet.observe.volume"}, Permissions: []string{"filesystem:observe"},
	}
}

func (h Handler) observe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if len(request.Intent) == 0 {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem observation intent is required"))
	}
	var envelope struct {
		Protocol string `json:"protocol"`
	}
	if err := json.Unmarshal(request.Intent, &envelope); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("filesystem observation intent is invalid"))
	}
	if envelope.Protocol == packetprotocol.Version {
		return h.observeSystemVolume(ctx, request)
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

func (h Handler) observeSystemVolume(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	var input packetprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("Packet observation intent is invalid"))
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if !input.Wants(packetprotocol.KindVolume) {
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "complete", Observation: &pluginprotocol.Observation{}})
	}
	available := h.config.SystemVolumeAvailable(ctx)
	var volume *packetprotocol.VolumeSummary
	if h.config.SystemVolumeCapacity != nil {
		if capacity, capacityAvailable := h.config.SystemVolumeCapacity(ctx); capacityAvailable {
			available = true
			volume = &packetprotocol.VolumeSummary{
				Scope: "system", CapacityBytes: capacity.CapacityBytes, AvailableBytes: capacity.AvailableBytes,
			}
		}
	}
	packetStatus := "unavailable"
	capabilities := []string{}
	if available {
		packetStatus = "available"
		capabilities = []string{"storage.local"}
	}
	observation := packetprotocol.Observation{
		ID: "packet:volume:system", Kind: packetprotocol.KindVolume, Name: "System volume",
		Status: packetStatus, Capabilities: capabilities, Volume: volume, ObservedAt: h.config.ObservedAt().UTC(),
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{
		Status: "complete", Message: "system Volume observed",
		Observation: &pluginprotocol.Observation{Packets: []packetprotocol.Observation{observation}},
	})
}

func systemVolumeRoot() string {
	if runtime.GOOS == "windows" {
		if volume := filepath.VolumeName(os.TempDir()); volume != "" {
			return volume + string(os.PathSeparator)
		}
	}
	return string(os.PathSeparator)
}

func status(available bool) string {
	if available {
		return "ready"
	}
	return "unavailable"
}
