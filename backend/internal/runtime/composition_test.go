package runtime

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/akive/xallet/backend/protocol/plugin"
)

func TestRuntimeCompositionLoadsAndResolvesPackageDependencies(t *testing.T) {
	root := t.TempDir()
	compositionPath := filepath.Join(root, "composition.xallet.yaml")
	if err := os.WriteFile(compositionPath, []byte(`
apiVersion: xallet.io/v1
kind: RuntimeComposition
id: desktop
packages:
  - id: xallet.manager.container
  - id: xallet.worker.site
requiredCapabilities:
  - container.create
`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XALLET_COMPOSITION", compositionPath)
	composition, err := LoadRuntimeComposition(root)
	if err != nil {
		t.Fatal(err)
	}
	if composition.ID != "desktop" || len(composition.Packages) != 2 {
		t.Fatalf("unexpected composition: %+v", composition)
	}

	catalog := NewCatalog(nil)
	catalog.pluginEntries = []PluginManifest{
		{ID: "xallet.manager.container", Version: "1.0.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager}, Capabilities: []string{"observe"}, Provides: []string{"container.create"}},
		{ID: "xallet.builder.node", Version: "1.0.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleBuilder}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Capabilities: []string{"observe"}, Provides: []string{"runtime.javascript"}},
		{ID: "xallet.worker.site", Version: "1.0.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker}, Capabilities: []string{"observe"}, Requires: []PackageRequirement{{PackageID: "xallet.builder.node", Version: "^1.0.0"}, {Capability: "container.create"}}},
	}
	resolved, err := catalog.PluginEntriesForComposition(composition)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 3 {
		t.Fatalf("expected selected Packages plus dependencies, got %+v", resolved)
	}
	if resolved[0].ID != "xallet.builder.node" || resolved[1].ID != "xallet.manager.container" || resolved[2].ID != "xallet.worker.site" {
		t.Fatalf("unexpected resolution order: %+v", resolved)
	}
}

func TestRuntimeCompositionRejectsMissingRequiredPackage(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.pluginEntries = []PluginManifest{{ID: "xallet.worker.site", Version: "1.0.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker}, Capabilities: []string{"observe"}, Requires: []PackageRequirement{{PackageID: "xallet.builder.missing"}}}}
	_, err := catalog.PluginEntriesForComposition(RuntimeComposition{Packages: []CompositionPackageReference{{ID: "xallet.worker.site"}}})
	if err == nil || !strings.Contains(err.Error(), "xallet.builder.missing") {
		t.Fatalf("expected missing Package error, got %v", err)
	}
}

func TestRuntimeCompositionUnsetKeepsDevelopmentPackages(t *testing.T) {
	t.Setenv("XALLET_COMPOSITION", "")
	composition, err := LoadRuntimeComposition(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if composition.Enabled() {
		t.Fatalf("unset composition should leave development composition open: %+v", composition)
	}
}

func TestRuntimeCompositionCanSelectKernelWithoutProviderPackages(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "minimal.yaml")
	if err := os.WriteFile(path, []byte("apiVersion: xallet.io/v1\nkind: RuntimeComposition\nid: kernel\npackages: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XALLET_COMPOSITION", path)
	composition, err := LoadRuntimeComposition(root)
	if err != nil {
		t.Fatal(err)
	}
	if !composition.Enabled() {
		t.Fatal("explicit empty composition should be enabled")
	}
	resolved, err := NewCatalog(nil).PluginEntriesForComposition(composition)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 0 {
		t.Fatalf("expected no provider Packages, got %+v", resolved)
	}
}

func TestRuntimeCompositionRejectsPlatformIncompatiblePackage(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.pluginEntries = []PluginManifest{{
		ID: "xallet.worker.foreign", Version: "1.0.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Capabilities: []string{"apply"}, Platforms: []string{"xallet-test/unknown"},
	}}
	_, err := catalog.PluginEntriesForComposition(RuntimeComposition{Configured: true, Packages: []CompositionPackageReference{{ID: "xallet.worker.foreign"}}})
	if err == nil || !strings.Contains(err.Error(), "incompatible with platform "+runtime.GOOS+"/"+runtime.GOARCH) {
		t.Fatalf("expected actionable platform diagnostic, got %v", err)
	}
}

func TestRuntimeCompositionRejectsUntrustedPackage(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.pluginEntries = []PluginManifest{{
		ID: "xallet.worker.untrusted", Version: "1.0.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Capabilities: []string{"apply"}, Trust: PackageTrustUntrusted,
	}}
	_, err := catalog.PluginEntriesForComposition(RuntimeComposition{Configured: true, Packages: []CompositionPackageReference{{ID: "xallet.worker.untrusted"}}})
	if err == nil || !strings.Contains(err.Error(), "untrusted") {
		t.Fatalf("expected untrusted Package diagnostic, got %v", err)
	}
}

func TestRuntimeCompositionRejectsSelectedPackageConflict(t *testing.T) {
	catalog := NewCatalog(nil)
	catalog.pluginEntries = []PluginManifest{
		{ID: "xallet.manager.one", Version: "1.0.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager}, Capabilities: []string{"observe"}, Conflicts: []PackageRequirement{{PackageID: "xallet.manager.two"}}},
		{ID: "xallet.manager.two", Version: "1.0.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager}, Capabilities: []string{"observe"}},
	}
	_, err := catalog.PluginEntriesForComposition(RuntimeComposition{Configured: true, Packages: []CompositionPackageReference{{ID: "xallet.manager.one"}, {ID: "xallet.manager.two"}}})
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("expected conflict diagnostic, got %v", err)
	}
}
