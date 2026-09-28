// Package filesystemvolume contains the bounded host-local filesystem volume
// mechanics used by the explicitly configured local XSI fallback.
package filesystemvolume

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	runtimepkg "runtime"
	"strings"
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
	if err := rejectSymlinkComponents(path); err != nil {
		return err
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	if err := rejectSymlinkComponents(path); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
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
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("local filesystem volume path is not a directory")
	}
	if err := rejectSymlinkComponents(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

// rejectSymlinkComponents checks the path immediately before and after a
// mutation. The Host Broker already resolves the admitted path; this second
// check prevents a Package from following a path component that changed after
// admission. Platform kernels with stronger open-by-handle primitives can
// replace this helper without changing the Package contract.
func rejectSymlinkComponents(path string) error {
	absolute, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("local filesystem volume path is invalid")
	}
	volume := filepath.VolumeName(absolute)
	root := volume + string(filepath.Separator)
	relative := strings.TrimPrefix(absolute, root)
	if volume == "" && !filepath.IsAbs(absolute) {
		return fmt.Errorf("local filesystem volume path must be absolute")
	}
	current := root
	if relative == "" {
		return nil
	}
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		if component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, statErr := os.Lstat(current)
		if os.IsNotExist(statErr) {
			return nil
		}
		if statErr != nil {
			return fmt.Errorf("local filesystem volume path cannot be inspected")
		}
		if info.Mode()&os.ModeSymlink != 0 && !allowedSystemAlias(current) {
			return fmt.Errorf("local filesystem volume path contains a symbolic link")
		}
	}
	return nil
}

// macOS keeps a few traditional absolute paths as aliases into /private.
// They are system-owned path aliases, not user-controlled volume components;
// allow only these exact mappings so a caller can use the normal temporary
// directory while symlinks inside the admitted volume path remain rejected.
func allowedSystemAlias(path string) bool {
	if runtimepkg.GOOS != "darwin" {
		return false
	}
	clean := filepath.Clean(path)
	switch clean {
	case "/var", "/tmp", "/etc":
		resolved, err := filepath.EvalSymlinks(clean)
		return err == nil && filepath.Clean(resolved) == filepath.Join("/private", clean)
	default:
		return false
	}
}
