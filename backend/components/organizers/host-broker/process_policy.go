package hostbroker

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

type platformProcessInspector struct{}

func (platformProcessInspector) InspectProcess(_ context.Context, intent hostprotocol.ProcessIntent) ProcessInspection {
	if err := intent.Validate(); err != nil {
		return ProcessInspection{Code: "host.process.invalid", Reason: "Host process intent is invalid"}
	}
	nativeWorkDir, err := resolveProcessWorkDir(intent.WorkDir)
	if err != nil {
		return ProcessInspection{Code: "host.process.workdir_unavailable", Reason: "Host process working directory is unavailable"}
	}
	resolvedIntent := intent
	resolvedIntent.WorkDir = nativeWorkDir
	path, err := resolveExecutable(resolvedIntent)
	if err != nil {
		return ProcessInspection{Code: "host.process.executable_unavailable", Reason: "Host process executable is unavailable"}
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ProcessInspection{Code: "host.process.executable_invalid", Reason: "Host process executable is not a regular file"}
	}
	inspection := inspectPlatformExecutable(path, info)
	if inspection.Allowed {
		inspection.NativeTarget = path
		inspection.NativeWorkDir = nativeWorkDir
		inspection.Enforcement = platformProcessEnforcement(path, nativeWorkDir)
	}
	return inspection
}

func resolveProcessWorkDir(workDir string) (string, error) {
	if strings.TrimSpace(workDir) == "" {
		return "", nil
	}
	path, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", errors.New("process working directory is not a directory")
	}
	return path, nil
}

func resolveExecutable(intent hostprotocol.ProcessIntent) (string, error) {
	command := strings.TrimSpace(intent.Command)
	if strings.ContainsRune(command, filepath.Separator) || (filepath.Separator != '/' && strings.ContainsRune(command, '/')) {
		path := command
		if !filepath.IsAbs(path) && strings.TrimSpace(intent.WorkDir) != "" {
			path = filepath.Join(intent.WorkDir, path)
		}
		absolute, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		return filepath.EvalSymlinks(absolute)
	}
	path, err := exec.LookPath(command)
	if err != nil {
		return "", err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}
