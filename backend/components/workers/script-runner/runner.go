// Package scriptrunner is the standalone Worker Package for approved local
// scripts. It owns command execution and returns only the normalized Worker
// lifecycle result required by xalletd.
package scriptrunner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	workerprotocol "github.com/akive/xallet/backend/protocol/worker"
	hostexec "github.com/akive/xallet/backend/sdk/hostexec"
)

const (
	DefaultPluginID      = "xallet.io/script-runner"
	DefaultPluginVersion = "0.1.0"
	maxActionOutput      = 32 * 1024
)

// Runner is the private execution seam for the Worker Package. Keeping it
// here makes command execution testable without importing the runtime core.
type Runner interface {
	Run(context.Context, string, string, []string) ([]byte, error)
}

type EnforcedRunner interface {
	RunWithEnforcement(context.Context, string, string, []string, hostprotocol.ProcessEnforcement) ([]byte, error)
}

type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, directory, command string, args []string) ([]byte, error) {
	return hostexec.Run(ctx, directory, command, args, hostprotocol.ProcessEnforcement{Mode: hostprotocol.ProcessEnforcementAdmissionOnly, Platform: "unknown", Mechanism: "legacy-runner"})
}

func (ExecRunner) RunWithEnforcement(ctx context.Context, directory, command string, args []string, enforcement hostprotocol.ProcessEnforcement) ([]byte, error) {
	return hostexec.Run(ctx, directory, command, args, enforcement)
}

type Config struct {
	PluginID string
	Version  string
	Runner   Runner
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
	if config.Runner == nil {
		config.Runner = ExecRunner{}
	}
	return Handler{config: config}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

// HandleContext serves the same Worker contract while preserving the request
// context supplied by a persistent Package transport. The host owns request
// deadlines; the Worker only uses that context while executing the command.
func (h Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(strings.TrimSpace(request.Plugin), h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("Worker Package %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if request.Kind != "" && request.Kind != pluginprotocol.KindWorker {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("script Worker supports worker operations, not %s", request.Kind))
	}

	switch request.Operation {
	case pluginprotocol.OperationHealth:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "healthy", Message: "script Worker is ready"})
	case pluginprotocol.OperationObserve:
		return pluginprotocol.NewResponse(request, h.observe(request, "ready", "healthy"))
	case pluginprotocol.OperationApply, pluginprotocol.OperationUpdate:
		return h.start(ctx, request)
	case pluginprotocol.OperationRemove:
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{
			Status: "stopped", Message: "Worker stopped", Observation: h.workerObservation(request, "stopped", "healthy"),
			Events: []workerprotocol.Event{workerprotocol.NewEvent(
				request.RequestID+":worker.stopped", "worker.stopped", workerPackageIDWithFallback(request, h.config.PluginID),
				workerIDWithFallback(request, workerPackageIDWithFallback(request, h.config.PluginID)), "stopped", "Worker stopped", time.Now().UTC(), nil,
			)},
		})
	default:
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("unsupported script Worker operation %q", request.Operation))
	}
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: h.config.Version, Protocol: pluginprotocol.Version,
		Roles: []string{"worker"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces: []pluginprotocol.Surface{pluginprotocol.SurfaceObservation, pluginprotocol.SurfaceAction, pluginprotocol.SurfaceReconciliation, pluginprotocol.SurfaceEventSource},
		Capabilities: []string{
			pluginprotocol.CapabilityApply, pluginprotocol.CapabilityObserve,
			pluginprotocol.CapabilityUpdate, pluginprotocol.CapabilityRemove,
			pluginprotocol.CapabilityHealth,
		},
		Provides:    []string{"worker.local-script"},
		Permissions: []string{"process"},
	}
}

func (h Handler) start(parent context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if request.Authorization == nil {
		return pluginprotocol.ErrorResponse(request, errors.New("Worker execution requires a Host authorization context"))
	}
	if err := request.Authorization.Validate(); err != nil {
		return pluginprotocol.ErrorResponse(request, errors.New("Worker authorization is invalid"))
	}
	if !request.Authorization.AllowsAction() {
		return pluginprotocol.ErrorResponse(request, errors.New("Worker execution is not authorized"))
	}
	if request.Authorization.RequestID != request.RequestID || request.Authorization.PackageID != request.PackageID ||
		request.Authorization.NodeID != request.NodeID || request.Authorization.WorkerID != request.WorkerID ||
		(request.Authorization.PocketID != "" && request.Authorization.PocketID != request.PocketID) ||
		(request.Authorization.ItemID != "" && request.Authorization.ItemID != request.ItemID) {
		return pluginprotocol.ErrorResponse(request, errors.New("Worker authorization does not match this script"))
	}
	if !request.Authorization.AllowsCapability(string(hostprotocol.CapabilityProcessSpawn)) {
		return pluginprotocol.ErrorResponse(request, errors.New("Worker authorization does not allow Host process spawning"))
	}
	if strings.TrimSpace(request.ApprovalID) == "" {
		return pluginprotocol.ErrorResponse(request, errors.New("Worker execution requires an approval"))
	}
	if request.Authorization.Decision == packageprotocol.AuthorizationApproved && request.Authorization.ApprovalID != request.ApprovalID {
		return pluginprotocol.ErrorResponse(request, errors.New("Worker execution approval does not match Host authorization"))
	}
	nativeIntent, enforcement, err := validateHostProcessDecision(request)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if strings.TrimSpace(request.Command) == "" {
		return pluginprotocol.ErrorResponse(request, errors.New("Worker command is required"))
	}

	ctx := parent
	if ctx == nil {
		ctx = context.Background()
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	var output []byte
	var runErr error
	if runner, ok := h.config.Runner.(EnforcedRunner); ok {
		output, runErr = runner.RunWithEnforcement(ctx, nativeIntent.WorkDir, nativeIntent.Command, nativeIntent.Args, enforcement)
	} else {
		output, runErr = h.config.Runner.Run(ctx, nativeIntent.WorkDir, nativeIntent.Command, nativeIntent.Args)
	}
	if runErr != nil {
		// The command's stderr and host path stay private to the Worker Package.
		return pluginprotocol.ErrorResponse(request, errors.New("Worker command failed"))
	}
	return pluginprotocol.NewResponse(request, pluginprotocol.Result{
		Status: "completed", Message: "Worker completed", Output: boundedOutput(output),
		Observation: h.workerObservation(request, "completed", "healthy"),
		Events: []workerprotocol.Event{workerprotocol.NewEvent(
			request.RequestID+":worker.completed", "worker.completed", workerPackageID(request), workerID(request),
			"completed", "Worker completed", time.Now().UTC(), nil,
		)},
	})
}

func validateHostProcessDecision(request pluginprotocol.Request) (hostprotocol.ProcessIntent, hostprotocol.ProcessEnforcement, error) {
	if strings.TrimSpace(request.LoadID) == "" {
		return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker execution requires a Load identity")
	}
	intent := hostprotocol.ProcessIntent{Command: request.Command, Args: append([]string(nil), request.Args...), WorkDir: request.WorkDir}
	for _, decision := range request.HostDecisions {
		if decision.Capability != hostprotocol.CapabilityProcessSpawn {
			continue
		}
		nativeIntent, enforcement, err := hostprotocol.PermittedProcessLaunch(
			decision, *request.Authorization, request.PackageID, request.NodeID,
			request.WorkerID, request.LoadID, intent, time.Now().UTC(),
		)
		if err != nil {
			return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker Host process permit is invalid")
		}
		return nativeIntent, enforcement, nil
	}
	return hostprotocol.ProcessIntent{}, hostprotocol.ProcessEnforcement{}, errors.New("Worker execution requires a Host process permit")
}

func (h Handler) observe(request pluginprotocol.Request, status, health string) pluginprotocol.Result {
	return pluginprotocol.Result{
		Status: status, Message: "Worker observation ready", Observation: h.workerObservation(request, status, health),
	}
}

func (h Handler) workerObservation(request pluginprotocol.Request, status, health string) *pluginprotocol.Observation {
	packageID := strings.TrimSpace(request.TargetPackageID)
	if packageID == "" {
		packageID = workerPackageIDWithFallback(request, h.config.PluginID)
	}
	workerID := workerIDWithFallback(request, packageID)
	return &pluginprotocol.Observation{
		ResourceCount: 1, ReadyCount: 1,
		Workers: []pluginprotocol.WorkerObservation{{
			ID: workerID, PackageID: packageID, BuilderPackageID: strings.TrimSpace(request.BuilderPackageID), ContainerID: strings.TrimSpace(request.ContainerID),
			Status: status, Health: health, Ownership: "managed",
		}},
	}
}

func workerPackageID(request pluginprotocol.Request) string {
	return workerPackageIDWithFallback(request, DefaultPluginID)
}

func workerPackageIDWithFallback(request pluginprotocol.Request, fallback string) string {
	packageID := strings.TrimSpace(request.PackageID)
	if packageID == "" {
		packageID = fallback
	}
	return packageID
}

func workerID(request pluginprotocol.Request) string {
	return workerIDWithFallback(request, workerPackageID(request))
}

func workerIDWithFallback(request pluginprotocol.Request, packageID string) string {
	workerID := strings.TrimSpace(request.WorkerID)
	if workerID == "" {
		workerID = strings.TrimSpace(request.LoadID)
	}
	if workerID == "" {
		workerID = "worker:package/" + identifierSegment(packageID)
	}
	return workerID
}

func boundedOutput(output []byte) string {
	value := strings.TrimSpace(string(output))
	if len(value) <= maxActionOutput {
		return value
	}
	return value[:maxActionOutput]
}

func identifierSegment(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var result strings.Builder
	lastDash := false
	for _, character := range value {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || character == '-' || character == '_' || character == '.' {
			result.WriteRune(character)
			lastDash = character == '-'
		} else if result.Len() > 0 && !lastDash {
			result.WriteByte('-')
			lastDash = true
		}
	}
	segment := strings.Trim(result.String(), "-")
	if segment == "" {
		return "local-script"
	}
	return segment
}
