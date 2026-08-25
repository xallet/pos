// Package processprobe contains native host process-count probing mechanics
// shared by the Process Observer Organizer Package and xalletd's fallback.
package processprobe

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	processprotocol "github.com/akive/xallet/backend/protocol/process"
)

type CommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type ExecCommandRunner struct{}

func (ExecCommandRunner) Run(ctx context.Context, command string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, command, args...).Output()
}

type Config struct {
	Runner CommandRunner
	OS     string
}

type Probe struct {
	config Config
}

func New(config Config) Probe {
	if strings.TrimSpace(config.OS) == "" {
		config.OS = runtime.GOOS
	}
	if config.Runner == nil {
		config.Runner = ExecCommandRunner{}
	}
	return Probe{config: config}
}

func (p Probe) Observe(ctx context.Context) processprotocol.Response {
	value := processprotocol.Response{Protocol: processprotocol.Version, OK: true, ObservedAt: time.Now().UTC()}
	if strings.EqualFold(p.config.OS, "windows") {
		value.Status = "unsupported"
		return value
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeContext := ctx
	cancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		probeContext, cancel = context.WithTimeout(ctx, 2*time.Second)
	}
	defer cancel()
	output, err := p.config.Runner.Run(probeContext, "ps", "-axo", "pid=")
	if err != nil {
		value.Status = "unavailable"
		if probeContext.Err() == context.DeadlineExceeded {
			value.Status = "timed-out"
		}
		value.Error = "host process observation failed"
		return value
	}
	value.Status = "complete"
	value.Count = countProcesses(string(output))
	return value
}

func countProcesses(output string) int {
	count := 0
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 1 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err == nil && pid > 0 {
			count++
		}
	}
	return count
}
