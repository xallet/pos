// Package environmentactivator implements a reusable Manager Package driver
// for installed software that must be made ready before a Pocket can use it.
// Registry config owns all provider commands; no provider catalog lives here.
package environmentactivator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	activationprotocol "github.com/akive/xallet/backend/protocol/activation"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	hostexec "github.com/akive/xallet/backend/sdk/hostexec"
)

const (
	DefaultPluginID      = "xallet.io/environment-activator"
	DefaultPluginVersion = "0.1.0"
)

type Command struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	WorkDir string   `json:"workDir,omitempty"`
}

func (command Command) intent() hostprotocol.ProcessIntent {
	return hostprotocol.ProcessIntent{Command: strings.TrimSpace(command.Command), Args: append([]string(nil), command.Args...), WorkDir: strings.TrimSpace(command.WorkDir)}
}

type ManifestConfig struct {
	ProviderID   string   `json:"providerId"`
	RuntimeID    string   `json:"runtimeId,omitempty"`
	Priority     int      `json:"priority,omitempty"`
	Capabilities []string `json:"capabilities"`
	Detect       Command  `json:"detect"`
	Ready        Command  `json:"ready"`
	Activate     Command  `json:"activate"`
	TimeoutSec   int      `json:"timeoutSeconds,omitempty"`
	PollMillis   int      `json:"pollMilliseconds,omitempty"`
}

func (config ManifestConfig) Validate() error {
	if strings.TrimSpace(config.ProviderID) == "" {
		return errors.New("environment activator config requires providerId")
	}
	if len(normalizeStrings(config.Capabilities)) == 0 {
		return errors.New("environment activator config requires capabilities")
	}
	for name, command := range map[string]Command{"detect": config.Detect, "ready": config.Ready, "activate": config.Activate} {
		if err := command.intent().Validate(); err != nil {
			return fmt.Errorf("environment activator %s command: %w", name, err)
		}
	}
	if config.TimeoutSec < 0 || config.PollMillis < 0 {
		return errors.New("environment activator timing values cannot be negative")
	}
	return nil
}

type Runner interface {
	Run(context.Context, hostprotocol.ProcessIntent) error
}

type EnforcedRunner interface {
	RunWithEnforcement(context.Context, hostprotocol.ProcessIntent, hostprotocol.ProcessEnforcement) error
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, intent hostprotocol.ProcessIntent) error {
	_, err := hostexec.Run(ctx, intent.WorkDir, intent.Command, intent.Args, hostprotocol.ProcessEnforcement{Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: "unknown", Mechanism: "legacy-runner"})
	return err
}

func (ExecRunner) RunWithEnforcement(ctx context.Context, intent hostprotocol.ProcessIntent, enforcement hostprotocol.ProcessEnforcement) error {
	_, err := hostexec.Run(ctx, intent.WorkDir, intent.Command, intent.Args, enforcement)
	return err
}

type Config struct {
	PluginID string
	Version  string
	Manifest ManifestConfig
	Runner   Runner
	Now      func() time.Time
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
	config.Manifest.ProviderID = strings.TrimSpace(config.Manifest.ProviderID)
	config.Manifest.RuntimeID = strings.ToLower(strings.TrimSpace(config.Manifest.RuntimeID))
	config.Manifest.Capabilities = normalizeStrings(config.Manifest.Capabilities)
	if config.Manifest.TimeoutSec <= 0 {
		config.Manifest.TimeoutSec = 45
	}
	if config.Manifest.PollMillis <= 0 {
		config.Manifest.PollMillis = 500
	}
	if config.Runner == nil {
		config.Runner = ExecRunner{}
	}
	if config.Now == nil {
		config.Now = time.Now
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
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("environment activator supports Manager operations, not %s", request.Kind))
	}
	if request.Operation == pluginprotocol.OperationHealth {
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "environment activator is ready"})
	}
	var input activationprotocol.Request
	if err := json.Unmarshal(request.Intent, &input); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("Package activation request payload is invalid"))
	}
	if err := input.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if expected := pluginOperation(input.Operation); expected != request.Operation {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Package activation operation %q must use %s", input.Operation, expected))
	}
	if input.RuntimeID != "" && !strings.EqualFold(input.RuntimeID, h.config.Manifest.RuntimeID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Package activation provider %q cannot supply runtime %q", h.config.Manifest.ProviderID, input.RuntimeID))
	}
	if !containsFold(h.config.Manifest.Capabilities, input.Capability) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Package activation provider %q does not supply %q", h.config.Manifest.ProviderID, input.Capability))
	}

	observation := h.observe(ctx)
	response := activationprotocol.Response{Protocol: activationprotocol.Version, RequestID: input.RequestID, Observation: observation}
	switch input.Operation {
	case activationprotocol.OperationObserve:
	case activationprotocol.OperationPlan:
		if !observation.Installed {
			return pluginprotocol.ErrorResponse(request, errors.New("Package activation provider is not installed"))
		}
		response.Plan = &activationprotocol.Plan{
			ProviderID: h.config.Manifest.ProviderID, RuntimeID: h.config.Manifest.RuntimeID,
			Capability: input.Capability, Process: h.config.Manifest.Activate.intent(), TimeoutSec: h.config.Manifest.TimeoutSec,
		}
	case activationprotocol.OperationActivate:
		if observation.Ready {
			break
		}
		if !observation.Installed {
			return pluginprotocol.ErrorResponse(request, errors.New("Package activation provider is not installed"))
		}
		nativeIntent, enforcement, err := validateAuthorization(request, h.config.Manifest.Activate.intent())
		if err != nil {
			return pluginprotocol.ErrorResponse(request, err)
		}
		response.Observation = h.activate(ctx, observation, nativeIntent, enforcement)
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("Package activation response encoding failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{
		Status: string(response.Observation.Status), Message: response.Observation.Message, Payload: payload,
	})
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	provides := append([]string{"package.activation"}, h.config.Manifest.Capabilities...)
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"manager"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceReconciliation, pluginprotocol.SurfaceAction},
		Capabilities: []string{pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityPlan, pluginprotocol.CapabilityApply, pluginprotocol.CapabilityHealth},
		Provides:     normalizeStrings(provides), Permissions: []string{"process"},
	}
}

func (h Handler) observe(ctx context.Context) activationprotocol.Observation {
	value := activationprotocol.Observation{
		ProviderID: h.config.Manifest.ProviderID, RuntimeID: h.config.Manifest.RuntimeID,
		Priority: h.config.Manifest.Priority, Capabilities: append([]string(nil), h.config.Manifest.Capabilities...),
		Status: activationprotocol.StatusNotInstalled, Message: "provider Package is not installed",
	}
	if h.config.Runner.Run(ctx, h.config.Manifest.Detect.intent()) != nil {
		return value
	}
	value.Installed = true
	value.Status = activationprotocol.StatusInstalled
	value.Message = "provider Package is installed but its runtime service is stopped"
	if h.config.Runner.Run(ctx, h.config.Manifest.Ready.intent()) == nil {
		value.Ready = true
		value.Status = activationprotocol.StatusReady
		value.Message = "provider runtime service is ready"
	}
	return value
}

func (h Handler) activate(parent context.Context, value activationprotocol.Observation, intent hostprotocol.ProcessIntent, enforcement hostprotocol.ProcessEnforcement) activationprotocol.Observation {
	if value.Ready || !value.Installed {
		return value
	}
	activationDeadline := h.config.Now().Add(time.Duration(h.config.Manifest.TimeoutSec) * time.Second)
	ctx, cancel := context.WithDeadline(parent, activationDeadline)
	defer cancel()
	var err error
	if runner, ok := h.config.Runner.(EnforcedRunner); ok {
		err = runner.RunWithEnforcement(ctx, intent, enforcement)
	} else {
		err = h.config.Runner.Run(ctx, intent)
	}
	if err != nil {
		value.Status = activationprotocol.StatusFailed
		value.Message = "provider runtime service could not be started"
		return value
	}
	value.Status = activationprotocol.StatusActivating
	value.Message = "provider runtime service is starting"
	ticker := time.NewTicker(time.Duration(h.config.Manifest.PollMillis) * time.Millisecond)
	defer ticker.Stop()
	for {
		if h.config.Runner.Run(ctx, h.config.Manifest.Ready.intent()) == nil {
			value.Ready = true
			value.Status = activationprotocol.StatusReady
			value.Message = "provider runtime service is ready"
			return value
		}
		select {
		case <-ctx.Done():
			if h.config.Now().Before(activationDeadline) {
				value.Status = activationprotocol.StatusActivating
				value.Message = "provider runtime service is still starting"
			} else {
				value.Status = activationprotocol.StatusFailed
				value.Message = "provider runtime service did not become ready before the activation deadline"
			}
			return value
		case <-ticker.C:
		}
	}
}

func validateAuthorization(request pluginprotocol.Request, intent hostprotocol.ProcessIntent) (hostprotocol.ProcessIntent, hostprotocol.ProcessEnforcement, error) {
	if request.Authorization == nil || !request.Authorization.AllowsAction() {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Package activation requires kernel authorization")
	}
	if request.Authorization.PackageID != request.PackageID || request.Authorization.NodeID != request.NodeID || request.Authorization.WorkerID != request.WorkerID {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Package activation authorization does not match the selected execution identity")
	}
	if !request.Authorization.AllowsCapability(string(hostprotocol.CapabilityProcessSpawn)) {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Package activation authorization does not include Host process access")
	}
	for _, decision := range request.HostDecisions {
		if decision.Capability != hostprotocol.CapabilityProcessSpawn {
			continue
		}
		nativeIntent, enforcement, err := hostprotocol.PermittedProcessLaunch(
			decision, *request.Authorization, request.PackageID, request.NodeID, request.WorkerID,
			request.LoadID, intent, time.Now().UTC(),
		)
		if err != nil {
			return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Package activation Host process permit is invalid")
		}
		return nativeIntent, enforcement, nil
	}
	return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Package activation requires a Host process permit")
}

func pluginOperation(operation activationprotocol.Operation) string {
	switch operation {
	case activationprotocol.OperationObserve:
		return pluginprotocol.OperationObserve
	case activationprotocol.OperationPlan:
		return pluginprotocol.OperationPlan
	default:
		return pluginprotocol.OperationApply
	}
}

func normalizeStrings(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value != "" && !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

func containsFold(values []string, wanted string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(wanted)) {
			return true
		}
	}
	return false
}
