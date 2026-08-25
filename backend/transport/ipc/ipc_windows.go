//go:build windows

package ipc

import (
	"context"
	"fmt"
	"net"
	"strings"

	"github.com/Microsoft/go-winio"
)

const (
	windowsPipePrefix       = `\\.\pipe\`
	windowsPipeSecuritySDDL = "D:P(A;;GA;;;SY)(A;;GA;;;OW)"
)

func validateEndpoint(endpoint string) error {
	if endpoint == "" {
		return fmt.Errorf("IPC endpoint is required")
	}
	if !strings.HasPrefix(strings.ToLower(endpoint), windowsPipePrefix) || len(endpoint) == len(windowsPipePrefix) {
		return fmt.Errorf("Windows IPC endpoint must be a named pipe under %s", windowsPipePrefix)
	}
	return nil
}

func listenEndpoint(endpoint string) (net.Listener, error) {
	if err := validateEndpoint(endpoint); err != nil {
		return nil, err
	}
	listener, err := winio.ListenPipe(endpoint, &winio.PipeConfig{
		// Restrict the pipe to the creating user and the Windows system
		// account. Package processes run by another user cannot connect.
		SecurityDescriptor: windowsPipeSecuritySDDL,
	})
	if err != nil {
		return nil, fmt.Errorf("listen on IPC named pipe %s: %w", endpoint, err)
	}
	return listener, nil
}

func dialEndpoint(ctx context.Context, endpoint string) (net.Conn, error) {
	if err := validateEndpoint(endpoint); err != nil {
		return nil, err
	}
	connection, err := winio.DialPipeContext(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("dial IPC named pipe %s: %w", endpoint, err)
	}
	return connection, nil
}

func cleanupEndpoint(string) {}
