// Package shellprobe contains bounded host command health-probe mechanics
// shared by the Shell Organizer Package and xalletd's unconfigured fallback.
package shellprobe

import (
	"context"
	"os"
	"os/exec"

	shellprotocol "github.com/akive/xallet/backend/protocol/shell"
)

type CommandRunner interface {
	Run(context.Context, string, map[string]string, string, ...string) error
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, directory string, environment map[string]string, command string, args ...string) error {
	process := exec.CommandContext(ctx, command, args...)
	process.Dir = directory
	if environment != nil {
		process.Env = os.Environ()
		for key, value := range environment {
			process.Env = append(process.Env, key+"="+value)
		}
	}
	return process.Run()
}

type Config struct{ Runner CommandRunner }

type Probe struct{ runner CommandRunner }

func New(config Config) Probe {
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	return Probe{runner: config.Runner}
}

func (p Probe) Observe(ctx context.Context, input shellprotocol.Request, environment map[string]string) (shellprotocol.Response, error) {
	if err := input.Validate(); err != nil {
		return shellprotocol.Response{}, err
	}
	value := shellprotocol.Response{Protocol: shellprotocol.Version, RequestID: input.RequestID, OK: true, Healthy: true}
	if err := p.runner.Run(ctx, input.WorkingDir, environment, input.Command, input.Args...); err != nil {
		value.Healthy = false
		value.Message = "shell command probe failed"
	}
	return value, nil
}
