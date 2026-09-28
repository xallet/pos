//go:build !windows

package runtime

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
)

func TestPackageIPCDirectoryMustBePrivate(t *testing.T) {
	for _, mode := range []os.FileMode{0700, 0750, 0777} {
		root := t.TempDir()
		endpoint, err := packageIPCEndpoint(root, "test")
		if err != nil {
			t.Fatal(err)
		}
		directory := filepath.Dir(endpoint)
		t.Cleanup(func() { _ = os.RemoveAll(directory) })
		if err := os.Chmod(directory, mode); err != nil {
			t.Fatal(err)
		}
		_, err = packageIPCEndpoint(root, "test")
		if (err == nil) != (mode == 0700) {
			t.Fatalf("mode %o accepted=%v", mode, err == nil)
		}
		info, err := os.Stat(directory)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatal("existing directory permissions changed")
		}
	}
}

func TestPackageIPCDirectoryRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	endpoint, err := packageIPCEndpointName(root, "test", goruntime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Dir(endpoint)
	if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(link) })
	if _, err := packageIPCEndpoint(root, "test"); err == nil {
		t.Fatal("symlinked IPC directory accepted")
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatal("symlink changed")
	}
}
