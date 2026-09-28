//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris

package ipc

import (
	"context"
	"fmt"
	"net"
	"os"
)

func listenEndpoint(endpoint string) (net.Listener, error) {
	if endpoint == "" {
		return nil, fmt.Errorf("IPC endpoint is required")
	}
	if info, err := os.Stat(endpoint); err == nil {
		if info.IsDir() {
			return nil, fmt.Errorf("IPC endpoint %s is a directory", endpoint)
		}
		return nil, fmt.Errorf("IPC endpoint %s already exists", endpoint)
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("inspect IPC endpoint: %w", err)
	}
	listener, err := net.Listen("unix", endpoint)
	if err != nil {
		return nil, fmt.Errorf("listen on IPC endpoint %s: %w", endpoint, err)
	}
	if err := os.Chmod(endpoint, 0o600); err != nil {
		_ = listener.Close()
		_ = os.Remove(endpoint)
		return nil, fmt.Errorf("secure IPC endpoint %s: %w", endpoint, err)
	}
	return listener, nil
}

func dialEndpoint(ctx context.Context, endpoint string) (net.Conn, error) {
	if endpoint == "" {
		return nil, fmt.Errorf("IPC endpoint is required")
	}
	connection, err := (&net.Dialer{}).DialContext(ctx, "unix", endpoint)
	if err != nil {
		return nil, fmt.Errorf("dial IPC endpoint %s: %w", endpoint, err)
	}
	return connection, nil
}

func cleanupEndpoint(endpoint string) {
	if endpoint != "" {
		_ = os.Remove(endpoint)
	}
}
