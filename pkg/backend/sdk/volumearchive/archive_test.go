package volumearchive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExportRestoreAndDigest(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nested", "value.txt"), []byte("xallet"), 0o600); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	if err := Export(context.Background(), &archive, root); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "snapshot.tar.gz")
	if err := os.WriteFile(archivePath, archive.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	size, digest, err := FileDigest(archivePath)
	if err != nil || size == 0 || len(digest) != 64 {
		t.Fatalf("digest = %d, %q, %v", size, digest, err)
	}
	destination := filepath.Join(t.TempDir(), "destination")
	if err := Restore(context.Background(), archivePath, destination); err != nil {
		t.Fatal(err)
	}
	value, err := os.ReadFile(filepath.Join(destination, "nested", "value.txt"))
	if err != nil || string(value) != "xallet" {
		t.Fatalf("restored value = %q, err = %v", value, err)
	}
}

func TestRestoreRejectsTraversalAndNonEmptyDestination(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "unsafe.tar.gz")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	gzipWriter := gzip.NewWriter(file)
	tarWriter := tar.NewWriter(gzipWriter)
	if err := tarWriter.WriteHeader(&tar.Header{Name: "../escape", Mode: 0o600, Size: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := tarWriter.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Restore(context.Background(), archivePath, filepath.Join(t.TempDir(), "destination")); err == nil {
		t.Fatal("traversal archive was accepted")
	}

	destination := t.TempDir()
	if err := os.WriteFile(filepath.Join(destination, "existing"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Restore(context.Background(), archivePath, destination); err == nil {
		t.Fatal("non-empty destination was accepted")
	}
	if err := os.Remove(filepath.Join(destination, "existing")); err != nil {
		t.Fatal(err)
	}
}
