package runtime

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
)

func testRepositoryRoot(t *testing.T) string {
	t.Helper()
	start := testSourceDirectory(t)
	for candidate := start; ; candidate = filepath.Dir(candidate) {
		registry := filepath.Join(candidate, "infra", "registry")
		if testDirectoryExists(registry) &&
			(testFileExists(filepath.Join(candidate, "go.mod")) || testFileExists(filepath.Join(candidate, "pkg", "backend", "go.mod"))) {
			return candidate
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			break
		}
	}
	t.Fatalf("cannot locate repository root above %s", start)
	return ""
}

func testModuleRoot(t *testing.T) string {
	t.Helper()
	start := testSourceDirectory(t)
	for candidate := start; ; candidate = filepath.Dir(candidate) {
		if testFileExists(filepath.Join(candidate, "go.mod")) {
			return candidate
		}
		parent := filepath.Dir(candidate)
		if parent == candidate {
			break
		}
	}
	t.Fatalf("cannot locate Go module root above %s", start)
	return ""
}

func testSourceDirectory(t *testing.T) string {
	t.Helper()
	_, source, _, ok := goruntime.Caller(0)
	if !ok {
		t.Fatal("cannot locate runtime test source")
	}
	return filepath.Dir(source)
}

func testFileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func testDirectoryExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
