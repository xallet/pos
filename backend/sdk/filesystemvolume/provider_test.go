package filesystemvolume

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestProviderEnsuresAndRemovesPrivateDirectory(t *testing.T) {
	root := t.TempDir()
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
