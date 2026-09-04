package hostbroker

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	hostprotocol "github.com/akive/xallet/backend/protocol/host"
)

func inspectFilesystemIntent(intent hostprotocol.FilesystemIntent) ProcessInspection {
	if err := intent.Validate(); err != nil {
		return ProcessInspection{Code: "host.filesystem.invalid", Reason: "Host filesystem intent is invalid"}
	}
	cleaned := filepath.Clean(intent.Path)
	if intent.Operation != "read" && isFilesystemRoot(cleaned) {
		return ProcessInspection{Code: "host.filesystem.root_denied", Reason: "Host policy does not allow mutation of a filesystem root"}
	}
	info, err := os.Stat(cleaned)
	if intent.Operation == "read" || intent.Operation == "remove" {
		if err != nil {
			return ProcessInspection{Code: "host.filesystem.unavailable", Reason: "Host filesystem target is unavailable"}
		}
		if intent.Operation == "remove" && info.Mode()&os.ModeSymlink != 0 {
			return ProcessInspection{Code: "host.filesystem.symlink_denied", Reason: "Host policy does not remove a filesystem symlink through this capability"}
		}
	} else if err != nil && !os.IsNotExist(err) {
		return ProcessInspection{Code: "host.filesystem.unavailable", Reason: "Host filesystem target cannot be inspected"}
	} else if os.IsNotExist(err) {
		parent, parentErr := nearestExistingParent(filepath.Dir(cleaned))
		if parentErr != nil || !parent.IsDir() {
			return ProcessInspection{Code: "host.filesystem.parent_unavailable", Reason: "Host filesystem parent is unavailable"}
		}
	}
	return ProcessInspection{Allowed: true, Code: "host.filesystem.allowed", Reason: "Host policy inspected and allowed this filesystem intent"}
}

func nearestExistingParent(path string) (os.FileInfo, error) {
	for {
		info, err := os.Stat(path)
		if err == nil {
			return info, nil
		}
		if !os.IsNotExist(err) {
			return nil, err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil, err
		}
		path = parent
	}
}

func isFilesystemRoot(path string) bool {
	volume := filepath.VolumeName(path)
	return path == string(filepath.Separator) || (volume != "" && path == volume+string(filepath.Separator))
}

func inspectNetworkIntent(intent hostprotocol.NetworkIntent) ProcessInspection {
	if err := intent.Validate(); err != nil {
		return ProcessInspection{Code: "host.network.invalid", Reason: "Host network intent is invalid"}
	}
	if intent.Operation == "connect" && intent.IsUnspecifiedHost() {
		return ProcessInspection{Code: "host.network.destination_denied", Reason: "Host policy requires a specific network destination"}
	}
	if intent.Operation == "listen" && intent.Port < 1024 {
		return ProcessInspection{Code: "host.network.privileged_port_denied", Reason: "Host policy does not allow an unprivileged Package to bind a privileged port"}
	}
	if address := net.ParseIP(strings.Trim(strings.TrimSpace(intent.Host), "[]")); intent.Operation == "connect" && address != nil && address.IsMulticast() {
		return ProcessInspection{Code: "host.network.multicast_denied", Reason: "Host policy requires a separately scoped multicast capability"}
	}
	return ProcessInspection{Allowed: true, Code: "host.network.allowed", Reason: "Host policy inspected and allowed this network intent"}
}

func inspectDisplayIntent(intent hostprotocol.DisplayIntent) ProcessInspection {
	if err := intent.Validate(); err != nil {
		return ProcessInspection{Code: "host.display.invalid", Reason: "Host display intent is invalid"}
	}
	switch runtime.GOOS {
	case "darwin", "linux", "windows":
		return ProcessInspection{Allowed: true, Code: "host.display.allowed", Reason: "Host policy inspected and allowed this display intent"}
	default:
		return ProcessInspection{Code: "host.display.platform_unsupported", Reason: "Host display enforcement is unsupported on this platform"}
	}
}

func inspectPeripheralIntent(intent hostprotocol.PeripheralIntent) ProcessInspection {
	if err := intent.Validate(); err != nil {
		return ProcessInspection{Code: "host.peripheral.invalid", Reason: "Host peripheral intent is invalid"}
	}
	switch strings.ToLower(strings.TrimSpace(intent.Class)) {
	case "*", "all", "raw":
		return ProcessInspection{Code: "host.peripheral.scope_denied", Reason: "Host policy requires a specific peripheral class"}
	default:
		return ProcessInspection{Allowed: true, Code: "host.peripheral.allowed", Reason: "Host policy inspected and allowed this peripheral intent"}
	}
}
