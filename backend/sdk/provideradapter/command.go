// Package provideradapter contains the reusable command-backed implementation
// used by standalone Xallet provider Packages. It depends only on public
// protocol contracts and approved local execution primitives.
package provideradapter

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type CommandRunner interface {
	Run(context.Context, string, string, []string) ([]byte, error)
}

type ObservationDecoder func([]byte) pluginprotocol.Result

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, dir, binary string, args []string) ([]byte, error) {
	command := exec.CommandContext(ctx, binary, args...)
	if strings.TrimSpace(dir) != "" {
		command.Dir = dir
	}
	return command.CombinedOutput()
}

type Config struct {
	PluginID       string
	Version        string
	Provider       string
	Kinds          []pluginprotocol.Kind
	Surfaces       []pluginprotocol.Surface
	Capabilities   []string
	SecretRefs     []packageprotocol.SecretReference
	ValidateBinary string
	ValidateArgs   []string
	PlanBinary     string
	PlanArgs       []string
	DeployBinary   string
	DeployArgs     []string
	ObserveBinary  string
	ObserveArgs    []string
	ObserveResult  ObservationDecoder
	RemoveBinary   func(project string) string
	RemoveArgs     func(project string) []string
	// RemoveRequiresProject is appropriate for provider CLIs such as Vercel
	// and Wrangler. Organizers such as Terraform and Kubernetes reconcile an
	// entire working directory and can remove without a project identifier.
	RemoveRequiresProject bool
	Runner                CommandRunner
}

type Handler struct {
	config Config
}

func NewHandler(config Config) Handler {
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	return Handler{config: config}
}

func (h Handler) Handle(request pluginprotocol.Request) pluginprotocol.Response {
	return h.HandleContext(context.Background(), request)
}

// HandleContext serves one request with the context owned by the Package
// transport. Persistent IPC callers use this to cancel provider commands when
// the kernel deadline or Package shutdown is reached.
func (h Handler) HandleContext(ctx context.Context, request pluginprotocol.Request) pluginprotocol.Response {
	if err := pluginprotocol.Validate(request); err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if request.Operation == pluginprotocol.OperationHandshake {
		return pluginprotocol.NewHandshakeResponse(request, h.descriptor())
	}
	if !strings.EqualFold(request.Plugin, h.config.PluginID) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("plugin %q cannot handle %q", h.config.PluginID, request.Plugin))
	}
	if h.config.Provider != "" && request.Provider != "" && !strings.EqualFold(request.Provider, h.config.Provider) {
		return pluginprotocol.ErrorResponse(request, fmt.Errorf("plugin provider %q cannot handle %q", h.config.Provider, request.Provider))
	}
	if request.Operation == pluginprotocol.OperationObserve && strings.TrimSpace(h.config.ObserveBinary) == "" {
		return pluginprotocol.NewResponse(request, pluginprotocol.Result{Status: "unknown", Message: "provider observation is not implemented by this plugin"})
	}

	binary, args, err := h.command(request)
	if err != nil {
		return pluginprotocol.ErrorResponse(request, err)
	}
	if !request.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, request.Deadline)
		defer cancel()
	}
	output, err := h.config.Runner.Run(ctx, request.WorkDir, binary, args)
	result := pluginprotocol.Result{Status: "accepted"}
	if request.Operation != pluginprotocol.OperationObserve {
		result.Output = string(output)
	}
	if err != nil {
		result.Status = "failed"
		result.Message = err.Error()
		return pluginprotocol.Response{Protocol: pluginprotocol.Version, RequestID: request.RequestID, Error: err.Error(), Result: &result}
	}
	if request.Operation == pluginprotocol.OperationObserve && h.config.ObserveResult != nil {
		result = h.config.ObserveResult(output)
		if result.Status == "" {
			result.Status = "accepted"
		}
		result.Output = ""
	} else if request.Operation == pluginprotocol.OperationObserve {
		result.Message = "provider observation is not normalized by this Package"
	}
	return pluginprotocol.NewResponse(request, result)
}

func (h Handler) descriptor() pluginprotocol.Descriptor {
	version := h.config.Version
	if version == "" {
		version = "0.1.0"
	}
	return pluginprotocol.Descriptor{
		ID: h.config.PluginID, Version: version, Protocol: pluginprotocol.Version,
		Kinds:        append([]pluginprotocol.Kind(nil), h.config.Kinds...),
		Surfaces:     append([]pluginprotocol.Surface(nil), h.config.Surfaces...),
		Capabilities: append([]string(nil), h.config.Capabilities...),
		SecretRefs:   append([]packageprotocol.SecretReference(nil), h.config.SecretRefs...),
	}
}

func (h Handler) command(request pluginprotocol.Request) (string, []string, error) {
	command := request.Command
	args := request.Args
	if request.Operation == pluginprotocol.OperationRemove {
		command = request.RemoveCommand
		args = request.RemoveArgs
	}
	if strings.TrimSpace(command) == "" {
		switch request.Operation {
		case pluginprotocol.OperationValidate:
			command = h.config.ValidateBinary
			args = h.config.ValidateArgs
		case pluginprotocol.OperationPlan:
			command = h.config.PlanBinary
			args = h.config.PlanArgs
		case pluginprotocol.OperationApply:
			command = h.config.DeployBinary
			args = h.config.DeployArgs
		case pluginprotocol.OperationObserve:
			command = h.config.ObserveBinary
			args = h.config.ObserveArgs
		case pluginprotocol.OperationRemove:
			if h.config.RemoveRequiresProject && strings.TrimSpace(request.Project) == "" {
				return "", nil, fmt.Errorf("%s plugin requires project or removeCommand to remove a deployment", h.config.PluginID)
			}
			if h.config.RemoveBinary == nil {
				return "", nil, fmt.Errorf("%s plugin does not support remove", h.config.PluginID)
			}
			command = h.config.RemoveBinary(request.Project)
			if h.config.RemoveArgs != nil {
				args = h.config.RemoveArgs(request.Project)
			}
		default:
			return "", nil, fmt.Errorf("unsupported adapter operation %q", request.Operation)
		}
	}
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", nil, fmt.Errorf("%s plugin command is empty", h.config.PluginID)
	}
	allArgs := append([]string(nil), fields[1:]...)
	allArgs = append(allArgs, args...)
	return fields[0], allArgs, nil
}
