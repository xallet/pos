package filesystemvolume

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProviderEnsuresAndRemovesPrivateDirectory(t *testing.T) {
	root := canonicalTestRoot(t)
	path := filepath.Join(root, "volume")
	provider := Provider{}

	if err := provider.EnsureVolume(context.Background(), path, map[string]string{"id": "volume-1"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		t.Fatal("volume path is not a directory")
	}
	if err := provider.RemoveVolume(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat removed volume = %v", err)
	}
}

func TestProviderPreservesCancellation(t *testing.T) {
	provider := Provider{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := provider.EnsureVolume(ctx, t.TempDir(), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("ensure error = %v", err)
	}
	if err := provider.RemoveVolume(ctx, filepath.Join(t.TempDir(), "volume")); !errors.Is(err, context.Canceled) {
		t.Fatalf("remove error = %v", err)
	}
}

func TestProviderRejectsSymlinkVolumePath(t *testing.T) {
	root := canonicalTestRoot(t)
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	provider := Provider{}
	if err := provider.EnsureVolume(context.Background(), filepath.Join(link, "volume"), nil); err == nil {
		t.Fatal("expected symlink volume path to be rejected")
	}
	if err := provider.RemoveVolume(context.Background(), link); err == nil {
		t.Fatal("expected symlink volume removal to be rejected")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("symlink target was removed: %v", err)
	}
}

func TestProviderRejectsNonDirectoryRemoval(t *testing.T) {
	root := canonicalTestRoot(t)
	file := filepath.Join(root, "not-a-volume")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (Provider{}).RemoveVolume(context.Background(), file); err == nil {
		t.Fatal("expected non-directory removal to be rejected")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("non-volume file was removed: %v", err)
	}
}

func canonicalTestRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return root
}
