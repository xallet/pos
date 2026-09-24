package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"

	transportipc "github.com/akive/xallet/backend/transport/ipc"
)

// Never unlink a listening process's endpoint or an unrelated filesystem file.
// An orphaned listener needs explicit recovery, not an implicit second process.
func preparePackageEndpoint(ctx context.Context, endpoint string) error {
	probeCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	client, dialErr := transportipc.DialPlugin(probeCtx, endpoint)
	if dialErr == nil {
		_ = client.Close()
		return errors.New("Package IPC endpoint is already in use")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if runtime.GOOS == "windows" {
		if isStaleConnectionError(dialErr) {
			return nil
		}
		return fmt.Errorf("Package IPC endpoint availability could not be established: %w", dialErr)
	}
	info, err := os.Lstat(endpoint)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return errors.New("Package IPC path is not a stale socket")
	}
	if !isStaleConnectionError(dialErr) {
		return fmt.Errorf("Package IPC endpoint availability could not be established: %w", dialErr)
	}
	if err := os.Remove(endpoint); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove stale Package socket: %w", err)
	}
	return nil
}

func isStaleConnectionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	if runtime.GOOS == "windows" {
		message := strings.ToLower(err.Error())
		return strings.Contains(message, "not found") || strings.Contains(message, "does not exist")
	}
	return false
}
