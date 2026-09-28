//go:build !windows

package runtime

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestPackageEndpointPreservesLiveListenerAndUnrelatedFiles(t *testing.T) {
	root, err := os.MkdirTemp("", "xp-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	endpoint := filepath.Join(root, "p.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: endpoint, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := preparePackageEndpoint(context.Background(), endpoint); err == nil {
		t.Fatal("live endpoint accepted")
	}
	if _, err := os.Lstat(endpoint); err != nil {
		t.Fatalf("live endpoint removed: %v", err)
	}
	listener.SetUnlinkOnClose(false)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if err := preparePackageEndpoint(context.Background(), endpoint); err != nil {
		t.Fatalf("stale socket rejected: %v", err)
	}
	if _, err := os.Lstat(endpoint); !os.IsNotExist(err) {
		t.Fatalf("stale socket remains: %v", err)
	}
	if err := os.WriteFile(endpoint, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := preparePackageEndpoint(context.Background(), endpoint); err == nil {
		t.Fatal("regular file accepted")
	}
	if value, err := os.ReadFile(endpoint); err != nil || string(value) != "keep" {
		t.Fatalf("file changed: %q %v", value, err)
	}
	link := filepath.Join(root, "link.sock")
	if err := os.Symlink(endpoint, link); err != nil {
		t.Fatal(err)
	}
	if err := preparePackageEndpoint(context.Background(), link); err == nil {
		t.Fatal("symlink accepted")
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("symlink removed: %v", err)
	}
}
