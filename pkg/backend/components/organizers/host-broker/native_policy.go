package hostbroker

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	hostprotocol "github.com/xallet/xallet/protocol/host"
)

func inspectFilesystemIntent(intent hostprotocol.FilesystemIntent) ProcessInspection {
	if err := intent.Validate(); err != nil {
		return ProcessInspection{Code: "host.filesystem.invalid", Reason: "Host filesystem intent is invalid"}
	}
	cleaned := filepath.Clean(intent.Path)
	if intent.Operation != "read" && isFilesystemRoot(cleaned) {
		return ProcessInspection{Code: "host.filesystem.root_denied", Reason: "Host policy does not allow mutation of a filesystem root"}
	}
	nativeTarget, targetIsSymlink, err := resolveFilesystemTarget(cleaned)
	if err != nil {
		return ProcessInspection{Code: "host.filesystem.unavailable", Reason: "Host filesystem path cannot be inspected safely"}
	}
	if intent.Operation == "remove" && targetIsSymlink {
		return ProcessInspection{Code: "host.filesystem.symlink_denied", Reason: "Host policy does not remove a symbolic link through this capability"}
	}
	_, err = os.Lstat(cleaned)
	if intent.Operation == "read" || intent.Operation == "remove" {
		if err != nil {
			return ProcessInspection{Code: "host.filesystem.unavailable", Reason: "Host filesystem target is unavailable"}
		}
	} else if err != nil && !os.IsNotExist(err) {
		return ProcessInspection{Code: "host.filesystem.unavailable", Reason: "Host filesystem target cannot be inspected"}
	} else if os.IsNotExist(err) {
		parent, parentErr := nearestExistingParent(filepath.Dir(cleaned))
		if parentErr != nil || !parent.IsDir() {
			return ProcessInspection{Code: "host.filesystem.parent_unavailable", Reason: "Host filesystem parent is unavailable"}
		}
	}
	return ProcessInspection{Allowed: true, Code: "host.filesystem.allowed", Reason: "Host policy inspected and allowed this filesystem intent", NativeTarget: nativeTarget}
}

// resolveFilesystemTarget canonicalizes all existing path components and then
// appends any missing leaf components. A consuming Package uses the canonical
// path carried by the permit, so a mutable symlink is not traversed again after
// admission.
func resolveFilesystemTarget(path string) (string, bool, error) {
	cleaned := filepath.Clean(path)
	info, err := os.Lstat(cleaned)
	if err == nil {
		resolved, resolveErr := filepath.EvalSymlinks(cleaned)
		return resolved, info.Mode()&os.ModeSymlink != 0, resolveErr
	}
	if !os.IsNotExist(err) {
		return "", false, err
	}
	ancestor := cleaned
	missing := []string{}
	for {
		info, err = os.Lstat(ancestor)
		if err == nil {
			break
		}
		if !os.IsNotExist(err) {
			return "", false, err
		}
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			return "", false, err
		}
		missing = append([]string{filepath.Base(ancestor)}, missing...)
		ancestor = parent
	}
	resolved, err := filepath.EvalSymlinks(ancestor)
	if err != nil {
		return "", false, err
	}
	resolvedInfo, err := os.Stat(resolved)
	if err != nil || !resolvedInfo.IsDir() {
		return "", false, errors.New("filesystem ancestor is not a directory")
	}
	return filepath.Join(append([]string{resolved}, missing...)...), false, nil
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

func inspectNetworkIntent(request hostprotocol.EnforcementRequest) ProcessInspection {
	if request.Network == nil {
		return ProcessInspection{Code: "host.network.invalid", Reason: "Host network intent is invalid"}
	}
	intent := *request.Network
	if err := intent.Validate(); err != nil {
		return ProcessInspection{Code: "host.network.invalid", Reason: "Host network intent is invalid"}
	}
	applicationListener := intent.Operation == "listen" && intent.Scope == hostprotocol.NetworkScopeApplication &&
		request.Authorization.AllowsCapability("gateway.application.listen") &&
		strings.TrimSpace(request.PocketID) != "" && strings.TrimSpace(request.ItemID) != ""
	peerRouteListener := intent.Operation == "listen" && intent.Scope == hostprotocol.NetworkScopePeerRoute &&
		request.Authorization.AllowsCapability("gateway.peer-route.listen") &&
		strings.TrimSpace(request.PocketID) != "" && strings.TrimSpace(request.ItemID) != ""
	if intent.Scope == hostprotocol.NetworkScopeApplication && !applicationListener {
		return ProcessInspection{Code: "host.network.application_scope_denied", Reason: "Host policy requires a kernel-admitted application gateway listener"}
	}
	if intent.Scope == hostprotocol.NetworkScopePeerRoute && !peerRouteListener {
		return ProcessInspection{Code: "host.network.peer_route_scope_denied", Reason: "Host policy requires a kernel-admitted peer-route listener"}
	}
	if intent.IsUnspecifiedHost() {
		if intent.Operation == "listen" && applicationListener {
			return ProcessInspection{Allowed: true, Code: "host.network.application_listener_allowed", Reason: "Host policy allowed the explicit application gateway listener"}
		}
		if intent.Operation == "listen" && peerRouteListener {
			return ProcessInspection{Allowed: true, Code: "host.network.peer_route_listener_allowed", Reason: "Host policy allowed the explicit peer-route listener"}
		}
		if intent.Operation == "listen" {
			return ProcessInspection{Code: "host.network.listener_scope_denied", Reason: "Host policy does not allow an implicit all-interface listener"}
		}
		return ProcessInspection{Code: "host.network.destination_denied", Reason: "Host policy requires a specific network destination"}
	}
	if intent.Operation == "listen" && intent.Port > 0 && intent.Port < 1024 {
		return ProcessInspection{Code: "host.network.privileged_port_denied", Reason: "Host policy does not allow an unprivileged Package to bind a privileged port"}
	}
	address := net.ParseIP(strings.Trim(strings.TrimSpace(intent.Host), "[]"))
	if intent.Operation == "listen" && address == nil && !strings.EqualFold(strings.TrimSpace(intent.Host), "localhost") {
		return ProcessInspection{Code: "host.network.listener_scope_denied", Reason: "Host policy requires a concrete local listener address"}
	}
	if address != nil && address.IsMulticast() {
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
