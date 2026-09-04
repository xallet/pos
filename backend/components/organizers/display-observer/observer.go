// Package displayobserver is the standalone Organizer Package for host
// display readiness observation.
package displayobserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	packetprotocol "github.com/akive/xallet/backend/protocol/packet"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/displayprobe"
)

const (
	DefaultPluginID      = "xallet.io/display-observer"
	DefaultPluginVersion = "0.1.0"
)

type Config struct {
	PluginID   string
	Version    string
	OS         string
	LookupEnv  func(string) (string, bool)
	Stat       func(string) error
	LookPath   func(string) (string, error)
	ReadFile   func(string) ([]byte, error)
	ObservedAt func() time.Time
}

type Handler struct {
	config Config
	probe  displayprobe.Probe
}

func NewHandler(config Config) Handler {
	if strings.TrimSpace(config.PluginID) == "" {
		config.PluginID = DefaultPluginID
	}
	if strings.TrimSpace(config.Version) == "" {
		config.Version = DefaultPluginVersion
	}
	if strings.TrimSpace(config.OS) == "" {
		config.OS = runtime.GOOS
	}
	return Handler{config: config, probe: displayprobe.New(displayprobe.Config{
		OS: config.OS, LookupEnv: config.LookupEnv, Stat: config.Stat,
		LookPath: config.LookPath, ReadFile: config.ReadFile, ObservedAt: config.ObservedAt,
	})}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("display observer supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "display observer is ready"})
	case pluginprotocol.OperationObserve:
		return h.observe(request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported display observer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"computer.display", "packet.observe.peripheral"}, Permissions: []string{"display:read"},
	}
}

func (h Handler) observe(request pluginprotocol.Request) pluginprotocol.Response {
	value := h.probe.Observe()
	value.RequestID = requestID(request)
	payload, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("display observation response encoding failed"))
	}
	result := pluginprotocol.Result{Status: "complete", Payload: payload}
	var packetRequest packetprotocol.Request
	if json.Unmarshal(request.Intent, &packetRequest) == nil && packetRequest.Protocol == packetprotocol.Version {
		if err := packetRequest.Validate(); err != nil {
			return pluginprotocol.ErrorResponse(request, err)
		}
		if packetRequest.Wants(packetprotocol.KindPeripheral) {
			status := "unavailable"
			count := 0
			if value.Native || value.X11.Available || value.Wayland.Available {
				status = "available"
				count = 1
			}
			observedAt := time.Now().UTC()
			if h.config.ObservedAt != nil {
				observedAt = h.config.ObservedAt().UTC()
			}
			result.Observation = &pluginprotocol.Observation{Packets: []packetprotocol.Observation{{
				ID: "packet:peripheral:display", Kind: packetprotocol.KindPeripheral, Name: "Display",
				Status: status, Capabilities: append([]string(nil), value.Capabilities...),
				Peripheral: &packetprotocol.PeripheralSummary{Class: "display", Count: count}, ObservedAt: observedAt,
			}}}
		}
	}
	return pluginprotocol.NewResponse(request, result)
}

func requestID(request pluginprotocol.Request) string {
	if strings.TrimSpace(request.RequestID) != "" {
		return request.RequestID
	}
	return "display-observer"
}
