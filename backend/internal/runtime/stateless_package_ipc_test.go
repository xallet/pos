package runtime

import (
	"context"
	"os"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestRegistryPackagesUsePersistentIPC(t *testing.T) {
	type packageCase struct {
		id   string
		name string
		role PackageRole
		kind pluginprotocol.Kind
	}
	cases := []packageCase{
		{id: "xallet.io/apk-manager", name: "xallet-package-apk-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/package-observer", name: "xallet-package-software-observer", role: PackageRoleOrganizer, kind: pluginprotocol.KindOrganizer},
		{id: "xallet.io/bun-builder", name: "xallet-package-bun-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/computer-observer", name: "xallet-package-computer-observer", role: PackageRoleOrganizer, kind: pluginprotocol.KindOrganizer},
		{id: "xallet.io/deno-builder", name: "xallet-package-deno-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/dotnet-builder", name: "xallet-package-dotnet-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/display-observer", name: "xallet-package-display-observer", role: PackageRoleOrganizer, kind: pluginprotocol.KindOrganizer},
		{id: "xallet.io/filesystem-observer", name: "xallet-package-filesystem-observer", role: PackageRoleOrganizer, kind: pluginprotocol.KindOrganizer},
		{id: "xallet.io/filesystem-organizer", name: "xallet-package-filesystem-organizer", role: PackageRoleOrganizer, kind: pluginprotocol.KindOrganizer},
		{id: "xallet.io/gcc-builder", name: "xallet-package-gcc-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/go-builder", name: "xallet-package-go-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/installer-manager", name: "xallet-package-installer-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/java-builder", name: "xallet-package-java-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/kotlin-builder", name: "xallet-package-kotlin-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/swift-builder", name: "xallet-package-swift-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/apt-manager", name: "xallet-package-apt-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/cargo-manager", name: "xallet-package-cargo-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/chocolatey-manager", name: "xallet-package-chocolatey-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/clang-builder", name: "xallet-package-clang-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/composer-manager", name: "xallet-package-composer-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/homebrew-manager", name: "xallet-package-homebrew-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/dnf-manager", name: "xallet-package-dnf-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/flatpak-manager", name: "xallet-package-flatpak-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/gem-manager", name: "xallet-package-gem-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/npm-manager", name: "xallet-package-npm-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/node-builder", name: "xallet-package-node-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/pip-manager", name: "xallet-package-pip-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/pnpm-manager", name: "xallet-package-pnpm-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/macports-manager", name: "xallet-package-macports-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/nix-manager", name: "xallet-package-nix-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/pacman-manager", name: "xallet-package-pacman-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/installer-observer", name: "xallet-package-installer-observer", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/lua-builder", name: "xallet-package-lua-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/oci-observer", name: "xallet-package-oci-observer", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/process-observer", name: "xallet-package-process-observer", role: PackageRoleOrganizer, kind: pluginprotocol.KindOrganizer},
		{id: "xallet.io/php-builder", name: "xallet-package-php-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/python-builder", name: "xallet-package-python-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/perl-builder", name: "xallet-package-perl-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/ruby-builder", name: "xallet-package-ruby-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/rust-builder", name: "xallet-package-rust-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/scoop-manager", name: "xallet-package-scoop-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/snap-manager", name: "xallet-package-snap-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/zig-builder", name: "xallet-package-zig-builder", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/shell-organizer", name: "xallet-package-shell-probe", role: PackageRoleOrganizer, kind: pluginprotocol.KindOrganizer},
		{id: "xallet.io/toolchain-observer", name: "xallet-package-toolchain-observer", role: PackageRoleBuilder, kind: pluginprotocol.KindPackage},
		{id: "xallet.io/virtualizer-observer", name: "xallet-package-virtualizer-observer", role: PackageRoleOrganizer, kind: pluginprotocol.KindVirtualizer},
		{id: "xallet.io/winget-manager", name: "xallet-package-winget-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
		{id: "xallet.io/yarn-manager", name: "xallet-package-yarn-manager", role: PackageRoleManager, kind: pluginprotocol.KindManager},
	}
	root := packageIPCWorkspaceForTest(t)
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(root, HostDesktop, store, nil)
	manifests := make([]PluginManifest, 0, len(cases))
	endpoints := make([]string, 0, len(cases))
	for _, testCase := range cases {
		binary := executablePackageForTest(t, testCase.name)
		manifests = append(manifests, PluginManifest{
			ID: testCase.id, Version: "0.1.0", Protocol: pluginprotocol.Version,
			Roles: []PackageRole{testCase.role}, Kinds: []pluginprotocol.Kind{testCase.kind},
			Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
			Capabilities: []string{"observe", "health"}, Executable: binary, Transport: "ipc",
		})
		endpoint, err := packageIPCEndpoint(root, testCase.id)
		if err != nil {
			t.Fatal(err)
		}
		endpoints = append(endpoints, endpoint)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := supervisor.ConfigurePlugins(ctx, root, manifests); err != nil {
		t.Fatalf("start stateless Package IPC composition: %v", err)
	}
	t.Cleanup(func() {
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutdownCancel()
		if err := supervisor.Shutdown(shutdownContext); err != nil {
			t.Errorf("stop stateless Package IPC composition: %v", err)
		}
	})
	for index, testCase := range cases {
		lifecycle, err := supervisor.CheckPluginHealth(ctx, testCase.id)
		if err != nil || lifecycle.Status != PluginStatusReady || !lifecycle.Ready {
			t.Fatalf("%s did not answer health over persistent IPC: state=%+v err=%v", testCase.id, lifecycle, err)
		}
		if _, err := os.Stat(endpoints[index]); err != nil {
			t.Fatalf("%s IPC endpoint was not created: %v", testCase.id, err)
		}
	}
	if err := supervisor.Shutdown(ctx); err != nil {
		t.Fatalf("shutdown stateless Package IPC composition: %v", err)
	}
	for index, testCase := range cases {
		if _, err := os.Stat(endpoints[index]); !os.IsNotExist(err) {
			t.Fatalf("%s IPC endpoint survived shutdown: err=%v", testCase.id, err)
		}
	}
}
