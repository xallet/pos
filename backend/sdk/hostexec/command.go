// Package hostexec contains the small public execution SDK shared by native
// Packages. It translates a Host broker permit into an OS process launch
// without importing xalletd or another Package's private implementation.
package hostexec

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

func Command(ctx context.Context, directory, command string, args []string, enforcement hostprotocol.ProcessEnforcement) (*exec.Cmd, error) {
	if strings.TrimSpace(command) == "" {
		return nil, errors.New("process command is required")
	}
	if err := enforcement.Validate(); err != nil {
		return nil, err
	}
	launchCommand := command
	launchArgs := append([]string(nil), args...)
	if enforcement.Mode == hostprotocol.ProcessEnforcementOSSandbox {
		if enforcement.Mechanism == "job-object" {
			// Job Objects contain the process after CreateProcess; the command
			// itself must remain the broker-resolved executable.
		} else {
			if strings.TrimSpace(enforcement.Launcher) == "" {
				return nil, errors.New("OS process enforcement requires a launcher")
			}
			launchCommand = enforcement.Launcher
			launchArgs = append(append([]string(nil), enforcement.LauncherArgs...), command)
			launchArgs = append(launchArgs, args...)
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	process := exec.CommandContext(ctx, launchCommand, launchArgs...)
	if strings.TrimSpace(directory) != "" {
		process.Dir = directory
	}
	process.Env = os.Environ()
	return process, nil
}

func Run(ctx context.Context, directory, command string, args []string, enforcement hostprotocol.ProcessEnforcement) ([]byte, error) {
	process, err := Command(ctx, directory, command, args, enforcement)
	if err != nil {
		return nil, err
	}
	if enforcement.Mode == hostprotocol.ProcessEnforcementOSSandbox && enforcement.Mechanism == "job-object" {
		var output bytes.Buffer
		process.Stdout = &output
		process.Stderr = &output
		if err := process.Start(); err != nil {
			return nil, err
		}
		release, err := AttachProcess(process.Process)
		if err != nil {
			_ = process.Process.Kill()
			_ = process.Wait()
			return nil, err
		}
		defer release()
		err = process.Wait()
		return output.Bytes(), err
	}
	return process.CombinedOutput()
}
