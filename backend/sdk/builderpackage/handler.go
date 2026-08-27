// Package builderpackage contains the shared protocol handler for standalone
// Builder Packages. It is an SDK, not a Package: scoped Package projects use
// it with their own identity and candidate set.
package builderpackage

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/toolchainprobe"
)

const (
	DefaultPluginID      = "xallet.io/toolchain-observer"
	DefaultPluginVersion = "0.1.0"
)

// Candidate describes one toolchain family without exposing its local path.
type Candidate = builderprotocol.Candidate

// ManifestConfig is the typed declarative configuration accepted by the
// reusable toolchain observer driver. Package identity remains outside this
// object and is supplied by xalletd through the startup environment.
type ManifestConfig struct {
	Candidates []Candidate `json:"candidates,omitempty"`
	Provides   []string    `json:"provides,omitempty"`
}

func (config ManifestConfig) Validate() error {
	if len(config.Candidates) == 0 {
		return fmt.Errorf("toolchain observer config requires at least one candidate")
	}
	for _, candidate := range config.Candidates {
		if err := candidate.Validate(); err != nil {
			return err
		}
	}
	if len(config.Provides) == 0 {
		return fmt.Errorf("toolchain observer config requires at least one provided capability")
	}
	for _, capability := range config.Provides {
		if strings.TrimSpace(capability) == "" {
			return fmt.Errorf("toolchain observer config contains an empty provided capability")
		}
	}
	return nil
}

// VersionRunner is the only execution seam needed by a Builder Package.
type VersionRunner = toolchainprobe.VersionRunner
type ExecVersionRunner = toolchainprobe.ExecVersionRunner

type Config struct {
	PluginID   string
	Version    string
	Candidates []Candidate
	Provides   []string
	LookPath   func(string) (string, error)
	Runner     VersionRunner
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
	if len(config.Provides) == 0 {
		config.Provides = []string{"runtime.toolchain-observation", "build.toolchain-observation"}
	}
	if config.LookPath == nil {
		config.LookPath = exec.LookPath
	}
	if config.Runner == nil {
		config.Runner = ExecVersionRunner{}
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
	if request.Kind != "" && request.Kind != pluginprotocol.KindPackage {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("toolchain observer supports Package observations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "toolchain observer is ready"})
	case pluginprotocol.OperationObserve:
		return pluginprotocol.NewResponse(request, h.observe(ctx, request))
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported toolchain observer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"builder"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     append([]string(nil), h.config.Provides...),
		Permissions:  []string{"process"},
	}
}

func (h Handler) observe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Result {
	candidates := append([]Candidate(nil), h.config.Candidates...)
	if len(request.Intent) > 0 {
		var input builderprotocol.Request
		if err := json.Unmarshal(request.Intent, &input); err == nil && input.Validate() == nil {
			candidates = append(candidates, input.Candidates...)
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeContext := ctx
	var cancel context.CancelFunc
	if request.Deadline.IsZero() {
		probeContext, cancel = context.WithTimeout(probeContext, 2*time.Second)
	} else {
		probeContext, cancel = context.WithDeadline(probeContext, request.Deadline)
	}
	defer cancel()
	packages := toolchainprobe.NewWithCandidates(toolchainprobe.Config{
		Candidates: candidates, LookPath: h.config.LookPath, Runner: h.config.Runner,
	}).Observe(probeContext)
	return pluginprotocol.Result{
		Status:  "ready",
		Message: fmt.Sprintf("observed %d Builder Packages", len(packages)),
		Observation: &pluginprotocol.Observation{
			ResourceCount: len(packages), ReadyCount: len(packages), Packages: packages,
		},
	}
}
