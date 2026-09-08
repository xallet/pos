package runtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPluginCacheSeparatesIdentitiesAndContainsPaths(t *testing.T) {
	root := t.TempDir()
	seen := map[string]bool{}
	for _, id := range []string{"example/package", "example_package", "example:package", "..", "../../outside"} {
		for _, version := range []string{"1.0.0", "../../outside", "/absolute", "CON", "Tag", "tag"} {
			path, err := pluginCachePath(root, PluginManifest{ID: id, Version: version})
			if err != nil {
				t.Fatal(err)
			}
			rel, err := filepath.Rel(filepath.Join(root, ".xallet", "plugins"), path)
			if err != nil || !filepath.IsLocal(rel) || len(strings.Split(rel, string(filepath.Separator))) != 4 {
				t.Fatalf("escaped cache: %q (%v)", path, err)
			}
			if seen[strings.ToLower(path)] {
				t.Fatalf("cache identity collision: %s %s", id, version)
			}
			seen[strings.ToLower(path)] = true
		}
	}
}

func TestPluginArtifactDownloadCannotEscapeCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("test artifact")) }))
	defer server.Close()
	root := t.TempDir()
	manifest := PluginManifest{ID: "../../outside", Version: "../../version", Artifacts: []PluginArtifact{{OS: runtime.GOOS, Arch: runtime.GOARCH, URL: server.URL}}}
	installed, err := installPlugin(context.Background(), root, manifest)
	if err != nil {
		t.Fatal(err)
	}
	want, err := pluginCachePath(root, manifest)
	if err != nil || installed != want {
		t.Fatalf("installed %s, want %s: %v", installed, want, err)
	}
	content, err := os.ReadFile(installed)
	if err != nil || string(content) != "test artifact" {
		t.Fatalf("artifact: %q %v", content, err)
	}
	server.Close()
	if cached, err := installPlugin(context.Background(), root, manifest); err != nil || cached != installed {
		t.Fatalf("offline cache: %s %v", cached, err)
	}
}

func TestSameVersionArtifactChangesUseSeparateCache(t *testing.T) {
	root := t.TempDir()
	a := PluginManifest{ID: "test", Version: "1", Artifacts: []PluginArtifact{{OS: runtime.GOOS, Arch: runtime.GOARCH, URL: "https://example.test/first"}}}
	first, err := pluginCachePath(root, a)
	if err != nil {
		t.Fatal(err)
	}
	a.Artifacts[0].URL = "https://example.test/second"
	second, err := pluginCachePath(root, a)
	if err != nil || second == first {
		t.Fatalf("changed source reused cache: %v", err)
	}
	a.Artifacts[0].SHA256 = strings.Repeat("a", 64)
	third, err := pluginCachePath(root, a)
	if err != nil || third == second {
		t.Fatalf("changed digest reused cache: %v", err)
	}
}
