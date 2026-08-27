// Package packageobserver contains the generic protocol handler for the
// registry-selected Package Observer Organizer Package.
package packageobserver

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/packageprobe"
)

const (
	// DefaultPluginID is used only when the reusable driver is exercised
	// directly. Installed registry definitions always provide their own
	// Package ID through XALLET_PACKAGE_ID.
	DefaultPluginID      = "xallet.io/package-observer"
	DefaultPluginVersion = "0.1.0"
)

type Candidate = packageprobe.Candidate
type PackageDefinition = packageprobe.PackageDefinition
type RelationshipDefinition = packageprobe.RelationshipDefinition

type ManifestConfig struct {
	Candidates []Candidate `json:"candidates"`
}

func (config ManifestConfig) Validate() error {
	if len(config.Candidates) == 0 {
		return fmt.Errorf("Package observer config requires at least one candidate")
	}
	seen := make(map[string]struct{}, len(config.Candidates))
	for _, candidate := range config.Candidates {
		if err := candidate.Validate(); err != nil {
			return err
		}
		id := strings.ToLower(strings.TrimSpace(candidate.PackageID))
		if _, exists := seen[id]; exists {
			return fmt.Errorf("Package observer config declares candidate %q more than once", candidate.PackageID)
		}
		seen[id] = struct{}{}
	}
	return nil
}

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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Package observer supports Organizer observations, not %s", request.Kind))
	}
	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "Package observer is ready"})
	case pluginprotocol.OperationObserve:
		observation := packageprobe.New(packageprobe.Config{
			Candidates: h.config.Candidates, LookPath: h.config.LookPath, PathExists: h.config.PathExists,
		}).Observe()
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{
			Status: "ready", Message: fmt.Sprintf("observed %d Packages", len(observation.Packages)), Observation: &observation,
		})
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported Package observer operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     []string{"computer.packages"}, Permissions: []string{"process"},
	}
}
