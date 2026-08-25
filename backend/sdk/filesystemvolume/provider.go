// Package filesystemvolume contains the bounded host-local filesystem volume
// mechanics used by the explicitly configured local XSI fallback.
package filesystemvolume

import (
	"context"
	"fmt"
	"os"
)

// Provider implements the host-local XSI volume boundary. Logical volume
// identity, lifecycle, labels, and authorization remain kernel-owned; this
// provider only creates and removes an already-resolved private path.
type Provider struct{}

func (Provider) EnsureVolume(ctx context.Context, path string, _ map[string]string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if path == "" {
		return fmt.Errorf("local filesystem volume path is required")
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("local filesystem volume path is not a directory")
	}
	return nil
}

func (Provider) RemoveVolume(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if path == "" {
		return fmt.Errorf("local filesystem volume path is required")
	}
	return os.RemoveAll(path)
}
