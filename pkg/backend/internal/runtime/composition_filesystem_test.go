package runtime

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRepositoryCompositionsResolveIndependentPackages(t *testing.T) {
	root := testRepositoryRoot(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []struct {
		name         string
		wantEmpty    bool
		wantPackages []string
	}{
		{name: "minimal", wantEmpty: true},
		{name: "desktop", wantPackages: []string{"xallet.io/google-chrome-observer", "xallet.io/display-organizer", "xallet.io/http-delivery", "xallet.io/oci-manager"}},
		{name: "guest", wantPackages: []string{"xallet.io/http-delivery"}},
		{name: "server", wantPackages: []string{"xallet.io/http-delivery", "xallet.io/terraform"}},
		{name: "development", wantPackages: []string{"xallet.io/bun-builder", "xallet.io/cargo-manager", "xallet.io/clang-builder", "xallet.io/composer-manager", "xallet.io/deno-builder", "xallet.io/dotnet-builder", "xallet.io/gcc-builder", "xallet.io/gem-manager", "xallet.io/go-builder", "xallet.io/homebrew-manager", "xallet.io/http-delivery", "xallet.io/java-builder", "xallet.io/kotlin-builder", "xallet.io/lua-builder", "xallet.io/macports-manager", "xallet.io/node-builder", "xallet.io/npm-manager", "xallet.io/perl-builder", "xallet.io/php-builder", "xallet.io/pip-manager", "xallet.io/pnpm-manager", "xallet.io/python-builder", "xallet.io/ruby-builder", "xallet.io/rust-builder", "xallet.io/swift-builder", "xallet.io/yarn-manager", "xallet.io/zig-builder"}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			compositionPath := filepath.Join(root, "infra", "registry", "compositions", profile.name+".xallet.yaml")
			t.Setenv("XALLET_COMPOSITION", compositionPath)
			composition, err := LoadRuntimeComposition(root)
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := catalog.PluginEntriesForComposition(composition)
			if err != nil {
				t.Fatal(err)
			}
			if profile.wantEmpty && len(resolved) != 0 {
				t.Fatalf("minimal composition selected provider Packages: %+v", resolved)
			}
			byID := make(map[string]PluginManifest, len(resolved))
			for _, manifest := range resolved {
				byID[manifest.ID] = manifest
				if manifest.Executable == "" {
					t.Errorf("selected Package %s has no executable", manifest.ID)
				}
			}
			for _, packageID := range profile.wantPackages {
				if _, found := byID[packageID]; !found {
					t.Errorf("desktop composition did not resolve Package %s", packageID)
				}
			}
		})
	}
}

func TestRepositoryCompositionsCanActivateWithoutBundledExecutables(t *testing.T) {
	root := testRepositoryRoot(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"minimal", "desktop", "guest", "server", "development"} {
		t.Run(profile, func(t *testing.T) {
			compositionPath := filepath.Join(root, "infra", "registry", "compositions", profile+".xallet.yaml")
			t.Setenv("XALLET_COMPOSITION", compositionPath)
			composition, err := LoadRuntimeComposition(root)
			if err != nil {
				t.Fatal(err)
			}
			selected, err := catalog.PluginEntriesForComposition(composition)
			if err != nil {
				t.Fatal(err)
			}
			// This smoke test exercises composition activation and kernel wiring;
			// Package executable startup is covered by the Package transport and
			// lifecycle tests. Clearing the executable paths keeps the test from
			// launching a developer's locally built provider processes.
			for index := range selected {
				selected[index].Executable = ""
				selected[index].Artifacts = nil
			}
			store := NewStore(HostDesktop, catalog)
			if control := store.ControlPlane(); control != nil {
				t.Cleanup(func() { _ = control.Close() })
			}
			supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
			if err := supervisor.ConfigurePlugins(context.Background(), root, selected); err != nil {
				t.Fatal(err)
			}
			server := NewServer(HostDesktop, catalog, store, supervisor)
			server.SetRuntimeComposition(composition, selected)
			if got := server.RuntimeComposition().ID; got != profile {
				t.Fatalf("activated composition id %q, want %q", got, profile)
			}
			if got := len(supervisor.ActivePluginManifests()); got != len(selected) {
				t.Fatalf("activated %d Package manifests, want %d", got, len(selected))
			}
		})
	}
}
