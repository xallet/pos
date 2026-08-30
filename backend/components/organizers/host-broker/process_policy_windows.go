//go:build windows

package hostbroker

import (
	"os"
	"path/filepath"
	"strings"
)

func inspectPlatformExecutable(path string, _ os.FileInfo) ProcessInspection {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".com":
		return ProcessInspection{Allowed: true, Code: "host.process.allowed", Reason: "Host policy inspected and allowed this Windows executable intent"}
	default:
		return ProcessInspection{Code: "host.process.shell_indirection_denied", Reason: "Host policy requires an explicit Windows executable"}
	}
}
