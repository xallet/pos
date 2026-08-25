// Package browserobserver is the standalone Manager Package that observes
// browser applications available on a Computer.
package browserobserver

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/browserprobe"
)

const (
	DefaultPluginID      = "xallet.io/browser-observer"
	DefaultPluginVersion = "0.1.0"
)

type Candidate = browserprobe.Candidate

type Config struct {
	PluginID   string
	Version    string
	Candidates []Candidate
	LookPath   func(string) (string, error)
	PathExists func(string) bool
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
	if config.PathExists == nil {
		config.PathExists = func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		}
	}
	return Handler{config: config}
}

func DefaultCandidates() []Candidate {
	return browserprobe.DefaultCandidates()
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
	if request.Kind != "" && request.Kind != pluginprotocol.KindManager {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("browser observer supports Manager observations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "browser observer is ready"})
	case pluginprotocol.OperationObserve:
		return pluginprotocol.NewResponse(request, h.observe())
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported browser observer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"manager"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"browser.runtime"}, Permissions: []string{"process"},
	}
}

func (h Handler) observe() pluginprotocol.Result {
	observation := browserprobe.New(browserprobe.Config{
		Candidates: h.config.Candidates, LookPath: h.config.LookPath, PathExists: h.config.PathExists,
	}).Observe()
	return pluginprotocol.Result{
		Status: "ready", Message: fmt.Sprintf("observed %d browser Manager Packages", len(observation.Packages)),
		Observation: &observation,
	}
}
