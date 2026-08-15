package runtime

import (
	"context"
	"fmt"
	"os"
)

// LocalXSI is the host-scoped XSI provider. It deliberately accepts the
// already-resolved UUID-backed path from the controller; logical volume IDs
// and lifecycle decisions remain outside the provider.
type LocalXSI struct{}

var _ XSI = LocalXSI{}

func (LocalXSI) EnsureVolume(ctx context.Context, path string, _ map[string]string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if path == "" {
		return fmt.Errorf("local XSI volume path is required")
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("local XSI volume path is not a directory")
	}
	return nil
}

func (LocalXSI) RemoveVolume(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.RemoveAll(path)
}
