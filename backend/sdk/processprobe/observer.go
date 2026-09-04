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
	if ctx == nil {
		ctx = context.Background()
	}
	probeContext := ctx
	cancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		probeContext, cancel = context.WithTimeout(ctx, 2*time.Second)
	}
	defer cancel()
	command, args := processCountCommand(p.config.OS)
	output, err := p.config.Runner.Run(probeContext, command, args...)
	if err != nil {
		value.Status = "unavailable"
		if probeContext.Err() == context.DeadlineExceeded {
			value.Status = "timed-out"
		}
		value.Error = "host process observation failed"
		return value
	}
	count, valid := countProcesses(p.config.OS, string(output))
	if !valid {
		value.Status = "unavailable"
		value.Error = "host process observation returned an invalid aggregate"
		return value
	}
	value.Status, value.Count = "complete", count
	return value
}

func processCountCommand(osName string) (string, []string) {
	if strings.EqualFold(osName, "windows") {
		// PowerShell performs the aggregation inside the OS process API so names,
		// executable paths, owners, and command lines never enter Xallet.
		return "powershell.exe", []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "(Get-Process | Measure-Object).Count"}
	}
	return "ps", []string{"-axo", "pid="}
}

func countProcesses(osName, output string) (int, bool) {
	if strings.EqualFold(osName, "windows") {
		count, err := strconv.Atoi(strings.TrimSpace(output))
		if err == nil && count >= 0 {
			return count, true
		}
		return 0, false
	}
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
	return count, true
}
