// Package installerpackage contains the shared protocol handler for
// standalone installer Manager Packages. It is an SDK, not a Package:
// provider-specific Package projects supply only identity and manager scope.
package installerpackage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/installerprobe"
)

const (
	DefaultPluginID      = "xallet.io/installer-manager"
	DefaultPluginVersion = "0.1.0"
)

// ManifestConfig is the typed declarative configuration accepted by the
// reusable installer Manager driver. An empty manager is reserved for the
// unscoped generic development Package; registry-scoped definitions must name
// the manager they own.
type ManifestConfig struct {
	Manager string                            `json:"manager"`
	Recipes []installerprotocol.BuilderRecipe `json:"recipes,omitempty"`
}

func (config ManifestConfig) Validate() error {
	manager := strings.ToLower(strings.TrimSpace(config.Manager))
	if manager == "" {
		return fmt.Errorf("installer Manager config requires manager")
	}
	seen := map[string]bool{}
	for index := range config.Recipes {
		recipe := config.Recipes[index]
		recipe.Capability = strings.ToLower(strings.TrimSpace(recipe.Capability))
		recipe.Manager = strings.ToLower(strings.TrimSpace(recipe.Manager))
		recipe.Package = strings.TrimSpace(recipe.Package)
		recipe.Binary = strings.TrimSpace(recipe.Binary)
		if recipe.Capability == "" || recipe.Package == "" || recipe.Binary == "" {
			return fmt.Errorf("installer recipe %d requires capability, package, and binary", index)
		}
		if recipe.Manager != manager {
			return fmt.Errorf("installer recipe %q belongs to Manager %q, not %q", recipe.Capability, recipe.Manager, manager)
		}
		if seen[recipe.Capability] {
			return fmt.Errorf("installer recipe for capability %q is duplicated", recipe.Capability)
		}
		seen[recipe.Capability] = true
	}
	return nil
}

type CommandRunner = installerprobe.CommandRunner
type ExecCommandRunner = installerprobe.ExecCommandRunner

type Config struct {
	PluginID string
	Version  string
	Manager  string
	Recipes  []installerprotocol.BuilderRecipe
	LookPath func(string) (string, error)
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
	config.Manager = strings.ToLower(strings.TrimSpace(config.Manager))
	config.Recipes = normalizeRecipes(config.Recipes, config.Manager)
	if config.LookPath == nil {
		config.LookPath = exec.LookPath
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
	if request.Kind != "" && request.Kind != pluginprotocol.KindManager {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("installer Manager supports Manager operations, not %s", request.Kind))
	}
	if request.Operation == pluginprotocol.OperationHealth {
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "installer Manager is ready"})
	}
	if request.Operation != pluginprotocol.OperationApply && request.Operation != pluginprotocol.OperationRemove && request.Operation != pluginprotocol.OperationObserve {
		return pluginprotocol.ErrorResponse(request, errors.New("installer Manager supports apply, remove, observe, and health"))
	}
	var input installerprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("installer Manager request payload is invalid"))
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if manager := h.config.Manager; manager != "" {
		if input.Manager != "" && !strings.EqualFold(strings.TrimSpace(input.Manager), manager) {
			return pluginprotocol.ErrorResponse(request, fmt.Errorf("scoped installer Manager %q cannot handle %q", manager, input.Manager))
		}
		input.Manager = manager
	}
	if input.RequestID == "" {
		input.RequestID = requestID(request)
	}
	if expected := pluginOperationFor(input.Operation); expected != request.Operation {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("installer operation %q must use %s", input.Operation, expected))
	}
	result, err := h.execute(ctx, request, input)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("installer Manager operation failed"))
	}
	return h.response(request, result)
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	provides := []string{"package.install.action", "package.remove.action", "package.update.action", "package.list", "package.builder.catalog"}
	if h.config.Manager != "" {
		provides = []string{installerprotocol.ScopedInstallActionCapability(h.config.Manager)}
	}
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"manager"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityHealth},
		Provides:     provides,
		Permissions:  []string{"process"},
	}
}

func (h Handler) response(request pluginprotocol.Request, value installerprotocol.Response) pluginprotocol.Response {
	payload, err := json.Marshal(value)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("installer Manager response encoding failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "ready", Payload: payload})
}

func (h Handler) execute(parent context.Context, request pluginprotocol.Request, input installerprotocol.Request) (installerprotocol.Response, error) {
	base := installerprotocol.Response{Protocol: installerprotocol.Version, RequestID: input.RequestID, OK: true}
	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	} else {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
	}
	switch input.Operation {
	case installerprotocol.OperationVerify:
		installed, err := h.verify(ctx, input)
		base.Installed = installed
		return base, err
	case installerprotocol.OperationInstall, installerprotocol.OperationRemove, installerprotocol.OperationUpdate:
		if err := h.change(ctx, input); err != nil {
			return base, err
		}
		base.Installed = input.Operation != installerprotocol.OperationRemove
		return base, nil
	case installerprotocol.OperationList:
		installations, err := h.list(ctx, input)
		base.Installations = installations
		return base, err
	case installerprotocol.OperationCatalog:
		base.Recipes = h.builderRecipes(input.Capability)
		if len(base.Recipes) == 0 {
			return base, fmt.Errorf("no trusted installation recipe for %s", input.Capability)
		}
		return base, nil
	default:
		return base, fmt.Errorf("unsupported installer operation %q", input.Operation)
	}
}

func (h Handler) builderRecipes(capability string) []installerprotocol.BuilderRecipe {
	recipes := h.config.Recipes
	if len(recipes) == 0 {
		// Development-only fallback for an unconfigured in-process handler. A
		// selected registry Manager Package supplies its recipes through config.
		recipes = installerprobe.BuilderRecipesFor(capability)
	}
	capability = strings.ToLower(strings.TrimSpace(capability))
	filteredCapability := make([]installerprotocol.BuilderRecipe, 0, len(recipes))
	for _, recipe := range recipes {
		if strings.EqualFold(strings.TrimSpace(recipe.Capability), capability) {
			filteredCapability = append(filteredCapability, recipe)
		}
	}
	recipes = filteredCapability
	if h.config.Manager == "" {
		return append([]installerprotocol.BuilderRecipe(nil), recipes...)
	}
	filtered := make([]installerprotocol.BuilderRecipe, 0, len(recipes))
	for _, recipe := range recipes {
		if strings.EqualFold(strings.TrimSpace(recipe.Manager), h.config.Manager) {
			filtered = append(filtered, recipe)
		}
	}
	return filtered
}

func normalizeRecipes(recipes []installerprotocol.BuilderRecipe, manager string) []installerprotocol.BuilderRecipe {
	if len(recipes) == 0 {
		return nil
	}
	result := make([]installerprotocol.BuilderRecipe, 0, len(recipes))
	for _, recipe := range recipes {
		recipe.Capability = strings.ToLower(strings.TrimSpace(recipe.Capability))
		recipe.Manager = strings.ToLower(strings.TrimSpace(recipe.Manager))
		recipe.Package = strings.TrimSpace(recipe.Package)
		recipe.Binary = strings.TrimSpace(recipe.Binary)
		if recipe.Manager == "" {
			recipe.Manager = manager
		}
		result = append(result, recipe)
	}
	return result
}

func (h Handler) actions() installerprobe.Actions {
	return installerprobe.NewActions(installerprobe.ActionConfig{LookPath: h.config.LookPath, Runner: h.config.Runner})
}

func (h Handler) verify(ctx context.Context, input installerprotocol.Request) (bool, error) {
	return h.actions().Verify(ctx, input.Package, input.Binary)
}

func (h Handler) change(ctx context.Context, input installerprotocol.Request) error {
	return h.actions().Change(ctx, input.Manager, input.Operation, input.Package, input.Command, input.Args)
}

func (h Handler) list(ctx context.Context, input installerprotocol.Request) ([]installerprotocol.Installation, error) {
	return h.actions().List(ctx, input.Manager)
}

func pluginOperationFor(operation installerprotocol.Operation) string {
	switch operation {
	case installerprotocol.OperationVerify, installerprotocol.OperationList, installerprotocol.OperationCatalog:
		return pluginprotocol.OperationObserve
	case installerprotocol.OperationRemove:
		return pluginprotocol.OperationRemove
	default:
		return pluginprotocol.OperationApply
	}
}

func requestID(request pluginprotocol.Request) string {
	if strings.TrimSpace(request.RequestID) != "" {
		return request.RequestID
	}
	return "installer-manager"
}
