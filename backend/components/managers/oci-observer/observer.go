// Package ocioobserver is the standalone Manager Package that observes local
// OCI engines as Container Managers and container Builders.
package ocioobserver

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/akive/xallet/backend/protocol/plugin"
)

const (
	DefaultPluginID      = "xallet.io/oci-observer"
	DefaultPluginVersion = "0.1.0"
)

type Candidate struct {
	ID           string
	Name         string
	Binary       string
	Capabilities []string
}

type VersionRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type ExecVersionRunner struct{}

func (ExecVersionRunner) Run(ctx context.Context, binary string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, binary, args...).CombinedOutput()
}

type Config struct {
	PluginID   string
	Version    string
	Candidates []Candidate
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
	if len(config.Candidates) == 0 {
		config.Candidates = DefaultCandidates()
	}
	if config.LookPath == nil {
		config.LookPath = exec.LookPath
	}
	if config.Runner == nil {
		config.Runner = ExecVersionRunner{}
	}
	return Handler{config: config}
}

func DefaultCandidates() []Candidate {
	candidates := []Candidate{
		{ID: "docker", Name: "Docker", Binary: "docker", Capabilities: []string{"oci.containers", "runtime.oci", "runtime.oci.docker", "image.oci"}},
		{ID: "podman", Name: "Podman", Binary: "podman", Capabilities: []string{"oci.containers", "runtime.oci", "runtime.oci.podman", "image.oci"}},
	}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, Candidate{ID: "apple-container", Name: "Apple Container", Binary: "container", Capabilities: []string{"oci.containers", "runtime.oci", "runtime.oci.apple-container", "image.oci"}})
	}
	return candidates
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("OCI observer supports Manager observations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "OCI observer is ready"})
	case pluginprotocol.OperationObserve:
		return pluginprotocol.NewResponse(request, h.observe(ctx, request))
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported OCI observer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"manager", "builder"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"oci.containers", "runtime.oci", "image.oci"}, Permissions: []string{"process"},
	}
}

func (h Handler) observe(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Result {
	if ctx == nil {
		ctx = context.Background()
	}
	packages := make([]pluginprotocol.PackageObservation, 0, len(h.config.Candidates))
	for _, candidate := range h.config.Candidates {
		if strings.TrimSpace(candidate.ID) == "" || strings.TrimSpace(candidate.Binary) == "" {
			continue
		}
		if _, err := h.config.LookPath(candidate.Binary); err != nil {
			continue
		}
		version := h.version(ctx, request, candidate.Binary)
		packages = append(packages, pluginprotocol.PackageObservation{
			ID: "package:oci/" + strings.ToLower(strings.TrimSpace(candidate.ID)), Name: candidate.Name,
			Kind: "container-manager", SourceKind: "engine", RuntimeID: candidate.ID,
			Roles: []string{"manager", "builder"}, Version: version, Status: "available", Health: "available", Ready: true,
			Capabilities: uniqueStrings(candidate.Capabilities),
		})
	}
	sort.Slice(packages, func(i, j int) bool { return packages[i].ID < packages[j].ID })
	return pluginprotocol.Result{
		Status: "ready", Message: fmt.Sprintf("observed %d OCI Manager Packages", len(packages)),
		Observation: &pluginprotocol.Observation{ResourceCount: len(packages), ReadyCount: len(packages), Packages: packages},
	}
}

func (h Handler) version(parent context.Context, request pluginprotocol.Request, binary string) string {
	ctx := parent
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
	output, err := h.config.Runner.Run(ctx, binary, "--version")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			if len(line) > 160 {
				return line[:160]
			}
			return line
		}
	}
	return ""
}

func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
