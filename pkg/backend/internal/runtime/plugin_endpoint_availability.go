package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"time"

	transportipc "github.com/xallet/xallet/transport/ipc"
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
		if errors.Is(dialErr, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("Package IPC endpoint availability could not be established: %w", dialErr)
	}
	info, statErr := os.Lstat(endpoint)
	if os.IsNotExist(statErr) {
		// Darwin can report EINVAL rather than ENOENT while dialing a socket
		// pathname that has not been created yet. The filesystem check is the
		// authoritative availability check here: no endpoint exists to reuse or
		// unlink, so it is safe to bind a new private listener.
		return nil
	}
	if statErr != nil {
		return statErr
	}
	if !errors.Is(dialErr, syscall.ECONNREFUSED) {
		return fmt.Errorf("Package IPC endpoint availability could not be established: %w", dialErr)
	}
	if info.Mode()&os.ModeSocket == 0 {
		return errors.New("Package IPC path is not a stale socket")
	}
	if err := os.Remove(endpoint); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove stale Package socket: %w", err)
	}
	return nil
}
