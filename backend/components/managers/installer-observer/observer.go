// Package installerobserver is the standalone Manager Package that observes
// local installers and the software they report as installed.
package installerobserver

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/installerprobe"
)

const (
	DefaultPluginID      = "xallet.io/installer-observer"
	DefaultPluginVersion = "0.1.0"
)

type Candidate = installerprobe.Candidate
type CommandRunner = installerprobe.CommandRunner
type ExecCommandRunner = installerprobe.ExecCommandRunner

type Config struct {
	PluginID   string
	Version    string
	Candidates []Candidate
	LookPath   func(string) (string, error)
	Runner     CommandRunner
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
	if len(config.Candidates) == 0 {
		config.Candidates = DefaultCandidates()
	}
	if config.LookPath == nil {
		config.LookPath = exec.LookPath
	}
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	return Handler{config: config}
}

func DefaultCandidates() []Candidate {
	return installerprobe.DefaultCandidates()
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
	if request.Kind != "" && request.Kind != pluginprotocol.KindManager {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("installer observer supports Manager observations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "installer observer is ready"})
	case pluginprotocol.OperationObserve:
		return pluginprotocol.NewResponse(request, h.observe(ctx, request))
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported installer observer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"manager"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"package.install", "package.list"}, Permissions: []string{"process"},
	}
}

func (h Handler) observe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Result {
	if ctx == nil {
		ctx = context.Background()
	}
	var cancel context.CancelFunc
	if request.Deadline.IsZero() {
		ctx, cancel = context.WithTimeout(ctx, 2*time.Second)
	} else {
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
	}
	defer cancel()
	observation := installerprobe.New(installerprobe.Config{
		Candidates: h.config.Candidates, LookPath: h.config.LookPath, Runner: h.config.Runner,
	}).Observe(ctx)
	return pluginprotocol.Result{
		Status:      "ready",
		Message:     fmt.Sprintf("observed %d installer Manager Packages and %d installations", len(observation.Packages), len(observation.Installations)),
		Observation: &observation,
	}
}
