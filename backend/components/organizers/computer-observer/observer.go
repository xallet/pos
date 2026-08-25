// Package computerobserver is the standalone Organizer Package that observes
// placement-safe host Computer facts.
package computerobserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	computerprotocol "github.com/akive/xallet/backend/protocol/computer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/computerprobe"
)

const (
	DefaultPluginID      = "xallet.io/computer-observer"
	DefaultPluginVersion = "0.1.0"
	computerSchema       = "xallet.computer.v1"
)

type CommandRunner = computerprobe.CommandRunner
type ReadFile = computerprobe.ReadFile
type Stat = computerprobe.Stat
type LookupEnv = computerprobe.LookupEnv
type Interfaces = computerprobe.Interfaces
type InterfaceAddrs = computerprobe.InterfaceAddrs

type Config struct {
	PluginID   string
	Version    string
	OS         string
	Arch       string
	Runtime    string
	CPUCount   func() int
	Run        CommandRunner
	ReadFile   ReadFile
	Stat       Stat
	LookupEnv  LookupEnv
	Interfaces Interfaces
	Addrs      InterfaceAddrs
	ObservedAt func() time.Time
}

type Handler struct {
	config Config
	probe  computerprobe.Probe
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
	if strings.TrimSpace(config.Arch) == "" {
		config.Arch = runtime.GOARCH
	}
	if strings.TrimSpace(config.Runtime) == "" {
		config.Runtime = runtime.Version()
	}
	return Handler{config: config, probe: computerprobe.New(computerprobe.Config{
		OS: config.OS, Arch: config.Arch, Runtime: config.Runtime, CPUCount: config.CPUCount,
		Run: config.Run, ReadFile: config.ReadFile, Stat: config.Stat, LookupEnv: config.LookupEnv,
		Interfaces: config.Interfaces, Addrs: config.Addrs, ObservedAt: config.ObservedAt,
	})}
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("computer observer supports Organizer operations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "computer observer is ready"})
	case pluginprotocol.OperationObserve:
		return h.observe(ctx, request)
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported computer observer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"computer.environment"}, Permissions: []string{"computer:read"},
	}
}

func (h Handler) observe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if ctx == nil {
		ctx = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	value, err := h.probe.Observe(ctx, computerprotocol.NewRequest(request.RequestID))
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("computer observation response encoding failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "complete", Payload: payload})
}
