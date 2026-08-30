//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package hostbroker

import "os"

func inspectPlatformExecutable(_ string, info os.FileInfo) ProcessInspection {
	if info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return ProcessInspection{Code: "host.process.elevation_denied", Reason: "Host policy does not allow set-user-ID or set-group-ID executables"}
	}
	if info.Mode().Perm()&0o111 == 0 {
		return ProcessInspection{Code: "host.process.not_executable", Reason: "Host process file is not executable"}
	}
	return ProcessInspection{Allowed: true, Code: "host.process.allowed", Reason: "Host policy inspected and allowed this executable intent"}
}
