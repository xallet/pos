//go:build !windows

package runtime

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackageIPCDirectoryMustBePrivate(t *testing.T) {
	for _, mode := range []os.FileMode{0700, 0750, 0777} {
		root := t.TempDir()
		directory := filepath.Join(root, ".xallet", "ipc")
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(directory, mode); err != nil {
			t.Fatal(err)
		}
		_, err := packageIPCEndpoint(root, "test")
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
	if err := os.Mkdir(filepath.Join(root, ".xallet"), 0700); err != nil {
		t.Fatal(err)
	}
	target := t.TempDir()
	link := filepath.Join(root, ".xallet", "ipc")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := packageIPCEndpoint(root, "test"); err == nil {
		t.Fatal("symlinked IPC directory accepted")
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatal("symlink changed")
	}
}
