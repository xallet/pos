// Package adaptercomponent contains the reusable command-backed implementation
// used by the standalone Cloudflare and Vercel provider components.
package adaptercomponent

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/akive/xallet/backend/internal/adapterprotocol"
)

type CommandRunner interface {
	Run(context.Context, string, string, []string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, dir, binary string, args []string) ([]byte, error) {
	command := exec.CommandContext(ctx, binary, args...)
	if strings.TrimSpace(dir) != "" {
		command.Dir = dir
	}
	return command.CombinedOutput()
}

type Config struct {
	Provider     string
	DeployBinary string
	DeployArgs   []string
	RemoveBinary func(project string) string
	RemoveArgs   func(project string) []string
	Runner       CommandRunner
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

func (h Handler) Handle(request adapterprotocol.Request) adapterprotocol.Response {
	if err := adapterprotocol.Validate(request); err != nil {
		return adapterprotocol.ErrorResponse(request, err)
	}
	if !strings.EqualFold(request.Provider, h.config.Provider) {
		return adapterprotocol.ErrorResponse(request, fmt.Errorf("adapter provider %q cannot handle %q", h.config.Provider, request.Provider))
	}
	if request.Operation == adapterprotocol.OperationHandshake {
		return adapterprotocol.NewResponse(request, adapterprotocol.Result{Status: "ready", Message: h.config.Provider + " adapter ready"})
	}
	if request.Operation == adapterprotocol.OperationObserve {
		return adapterprotocol.NewResponse(request, adapterprotocol.Result{Status: "unknown", Message: "provider observation is not implemented by this component"})
	}

	binary, args, err := h.command(request)
	if err != nil {
		return adapterprotocol.ErrorResponse(request, err)
	}
	output, err := h.config.Runner.Run(context.Background(), request.WorkDir, binary, args)
	result := adapterprotocol.Result{Status: "accepted", Output: string(output)}
	if err != nil {
		result.Status = "failed"
		result.Message = err.Error()
		return adapterprotocol.Response{Protocol: adapterprotocol.Version, RequestID: request.RequestID, Error: err.Error(), Result: &result}
	}
	return adapterprotocol.NewResponse(request, result)
}

func (h Handler) command(request adapterprotocol.Request) (string, []string, error) {
	command := request.Command
	args := request.Args
	if request.Operation == adapterprotocol.OperationRemove {
		command = request.RemoveCommand
		args = request.RemoveArgs
	}
	if strings.TrimSpace(command) == "" {
		switch request.Operation {
		case adapterprotocol.OperationDeploy:
			command = h.config.DeployBinary
			args = h.config.DeployArgs
		case adapterprotocol.OperationRemove:
			if strings.TrimSpace(request.Project) == "" {
				return "", nil, fmt.Errorf("%s adapter requires project or removeCommand to remove a deployment", h.config.Provider)
			}
			if h.config.RemoveBinary == nil {
				return "", nil, fmt.Errorf("%s adapter does not support remove", h.config.Provider)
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
		return "", nil, fmt.Errorf("%s adapter command is empty", h.config.Provider)
	}
	allArgs := append([]string(nil), fields[1:]...)
	allArgs = append(allArgs, args...)
	return fields[0], allArgs, nil
}
