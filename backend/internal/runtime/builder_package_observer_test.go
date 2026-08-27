package runtime

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	builderprotocol "github.com/akive/xallet/backend/protocol/builder"
	"github.com/akive/xallet/backend/protocol/plugin"
)

type recordingBuilderPackage struct{}

func (recordingBuilderPackage) ID() string { return "xallet.io/toolchain-observer" }

func (recordingBuilderPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: recordingBuilderPackage{}.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"builder"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve},
	}
}

func (recordingBuilderPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingBuilderPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingBuilderPackage) Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "ready", Observation: &pluginprotocol.Observation{
		Packages: []pluginprotocol.PackageObservation{{
			ID: "package:toolchain/go", Name: "Go", Kind: "toolchain", SourceKind: "toolchain", Roles: []string{"builder"}, Version: "go1.24.0",
			Status: "ready", Health: "healthy", Ready: true, Capabilities: []string{"build.go"},
		}},
	}}, nil
}

type recordingPackageObserver struct{}

func (recordingPackageObserver) ID() string { return "xallet.io/package-observer" }

func (recordingPackageObserver) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: recordingPackageObserver{}.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve}, Provides: []string{"computer.packages"},
	}
}

func (recordingPackageObserver) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingPackageObserver) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingPackageObserver) Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "ready", Observation: &pluginprotocol.Observation{
		Packages: []pluginprotocol.PackageObservation{
			{
				ID: "package:manager/browser/chrome", Name: "Chrome", Kind: "browser",
				Roles: []string{"manager"}, Status: "available", Health: "available", Ready: true, Capabilities: []string{"browser.runtime"},
			},
			{
				ID: "package:builder/browser-engine/chrome", Name: "Chromium Web Engine", Kind: "browser-engine",
				SourceKind: "browser-engine", Roles: []string{"builder"}, Status: "available", Health: "available", Ready: true,
				Capabilities: []string{"runtime.v8", "runtime.web"},
			},
		},
		Relations: []pluginprotocol.PackageRelationObservation{{From: "package:manager/browser/chrome", To: "package:builder/browser-engine/chrome", Kind: "hosts"}},
	}}, nil
}

type recordingInstallerManagerPackage struct{}

func (recordingInstallerManagerPackage) ID() string { return "xallet.io/installer-observer" }

func (recordingInstallerManagerPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: recordingInstallerManagerPackage{}.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"manager"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve},
	}
}

func (recordingInstallerManagerPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingInstallerManagerPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingInstallerManagerPackage) Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "ready", Observation: &pluginprotocol.Observation{
		Packages: []pluginprotocol.PackageObservation{{
			ID: "package:manager/homebrew", Name: "Homebrew", Kind: "installer", SourceKind: "installer", Roles: []string{"manager"}, Version: "Homebrew 4.4.0",
			Status: "available", Health: "available", Ready: true, Capabilities: []string{"package.install", "package.list"},
		}},
		Installations: []pluginprotocol.InstallationObservation{{
			ID: "package:homebrew/jq", PackageID: "package:manager/homebrew", Name: "jq", Version: "1.7.1", Status: "installed",
		}},
		Relations: []pluginprotocol.PackageRelationObservation{{
			From: "package:manager/homebrew", To: "package:homebrew/jq", Kind: "provides", Evidence: []string{"manager.list"}, Confidence: "high",
		}},
	}}, nil
}

type recordingOCIPackage struct{}

func (recordingOCIPackage) ID() string { return "xallet.io/oci-observer" }

func (recordingOCIPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: recordingOCIPackage{}.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"manager", "builder"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve},
	}
}

func (recordingOCIPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingOCIPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingOCIPackage) Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "ready", Observation: &pluginprotocol.Observation{
		Packages: []pluginprotocol.PackageObservation{{
			ID: "package:oci/docker", Name: "Docker", Kind: "container-manager", SourceKind: "engine", RuntimeID: "docker",
			Roles: []string{"manager", "builder"}, Version: "27.0", Status: "available", Health: "available", Ready: true,
			Capabilities: []string{"oci.containers", "runtime.oci"},
		}},
	}}, nil
}

type recordingVirtualizerPackage struct{}

func (recordingVirtualizerPackage) ID() string { return "xallet.io/virtualizer-observer" }

func (recordingVirtualizerPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: recordingVirtualizerPackage{}.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"organizer"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindVirtualizer},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve},
	}
}

func (recordingVirtualizerPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingVirtualizerPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (recordingVirtualizerPackage) Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "ready", Observation: &pluginprotocol.Observation{
		Packages: []pluginprotocol.PackageObservation{{
			ID: "package:virtualization/qemu", Name: "QEMU", Kind: "virtualizer", SourceKind: "virtualization",
			Roles: []string{"organizer"}, Version: "9.0", Status: "available", Health: "available", Ready: true,
			Capabilities: []string{"computer.guest.create"},
		}},
	}}, nil
}

func TestRuntimeInventoryPrefersStandaloneBuilderPackage(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-builder", DisplayName: "Builder"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetPlugin(recordingBuilderPackage{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found HostRuntimePackage
	for _, value := range inventory.Packages {
		if value.ID == "package:toolchain/go" {
			found = value
			break
		}
	}
	if found.Version != "go1.24.0" || found.Name != "Go" || found.SourceKind != "toolchain" || !packageHasRole(found, PackageRoleBuilder) || found.ObservedAt.IsZero() {
		t.Fatalf("standalone Builder Package was not authoritative: %+v", found)
	}
	if found.ObservedAt.Before(time.Now().UTC().Add(-time.Minute)) {
		t.Fatalf("unexpected observation timestamp: %s", found.ObservedAt)
	}
}

type recordingCandidateBuilderPackage struct {
	invocation PluginInvocation
}

func (p *recordingCandidateBuilderPackage) ID() string { return "xallet.io/toolchain-observer" }

func (p *recordingCandidateBuilderPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version}
}

func (p *recordingCandidateBuilderPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingCandidateBuilderPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingCandidateBuilderPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocation = invocation
	return pluginprotocol.Result{Status: "ready", Observation: &pluginprotocol.Observation{Packages: []pluginprotocol.PackageObservation{{
		ID: "package:service/acme", Name: "Acme", Kind: "service", Status: "ready", Health: "healthy", Ready: true,
		Capabilities: []string{"runtime.acme"},
	}}}}, nil
}

func TestBuilderPackageReceivesTypedServiceCandidates(t *testing.T) {
	catalog := NewCatalog([]Manifest{{
		ID: "acme-load", ServiceID: "acme", Name: "Acme", Capabilities: []string{"runtime.acme"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverScriptedLoad, Binary: "acme"}}},
	}})
	store, err := NewPersistentStore(HostDesktop, catalog, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	candidates := store.ControlPlane().builderServiceCandidates()
	if len(candidates) != 1 || candidates[0].PackageID != "package:service/acme" || candidates[0].Commands[0] != "acme" {
		t.Fatalf("unexpected service Builder candidates: %+v", candidates)
	}
	packageValue := &recordingCandidateBuilderPackage{}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetPlugin(packageValue)
	if _, err := supervisor.ObserveBuilderPackages(context.Background(), time.Now().UTC(), candidates); err != nil {
		t.Fatal(err)
	}
	var request builderprotocol.Request
	if err := json.Unmarshal(packageValue.invocation.Intent, &request); err != nil {
		t.Fatal(err)
	}
	if err := request.Validate(); err != nil || len(request.Candidates) != 1 || request.Candidates[0].PackageID != "package:service/acme" {
		t.Fatalf("unexpected typed Builder request: %+v err=%v", request, err)
	}
}

type recordingScopedBuilderPackage struct {
	id         string
	capability string
	packageID  string
}

func (p recordingScopedBuilderPackage) ID() string { return p.id }

func (p recordingScopedBuilderPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.id, Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []string{"builder"}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceObservation},
		Capabilities: []string{pluginprotocol.CapabilityObserve}, Provides: []string{p.capability},
	}
}

func (p recordingScopedBuilderPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p recordingScopedBuilderPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p recordingScopedBuilderPackage) Invoke(context.Context, PluginInvocation) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{Status: "ready", Observation: &pluginprotocol.Observation{Packages: []pluginprotocol.PackageObservation{{
		ID: p.packageID, Name: p.packageID, Kind: "toolchain", SourceKind: "toolchain", Roles: []string{"builder"},
		Status: "ready", Health: "healthy", Ready: true,
	}}}}, nil
}

func TestBuilderObservationMergesSelectedScopedPackages(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	toolchain := recordingScopedBuilderPackage{
		id: "xallet.io/toolchain-observer", capability: "runtime.toolchain-observation", packageID: "package:toolchain/legacy",
	}
	python := recordingScopedBuilderPackage{
		id: "xallet.io/python-builder", capability: builderprotocol.ScopedObservationCapability("python"), packageID: "package:toolchain/python",
	}
	node := recordingScopedBuilderPackage{
		id: "xallet.io/node-builder", capability: builderprotocol.ScopedObservationCapability("node"), packageID: "package:toolchain/node",
	}
	goBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/go-builder", capability: builderprotocol.ScopedObservationCapability("go"), packageID: "package:toolchain/go",
	}
	rustBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/rust-builder", capability: builderprotocol.ScopedObservationCapability("rust"), packageID: "package:toolchain/rust",
	}
	javaBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/java-builder", capability: builderprotocol.ScopedObservationCapability("java"), packageID: "package:toolchain/java",
	}
	phpBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/php-builder", capability: builderprotocol.ScopedObservationCapability("php"), packageID: "package:toolchain/php",
	}
	bunBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/bun-builder", capability: builderprotocol.ScopedObservationCapability("bun"), packageID: "package:toolchain/bun",
	}
	denoBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/deno-builder", capability: builderprotocol.ScopedObservationCapability("deno"), packageID: "package:toolchain/deno",
	}
	perlBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/perl-builder", capability: builderprotocol.ScopedObservationCapability("perl"), packageID: "package:toolchain/perl",
	}
	rubyBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/ruby-builder", capability: builderprotocol.ScopedObservationCapability("ruby"), packageID: "package:toolchain/ruby",
	}
	luaBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/lua-builder", capability: builderprotocol.ScopedObservationCapability("lua"), packageID: "package:toolchain/lua",
	}
	dotnetBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/dotnet-builder", capability: builderprotocol.ScopedObservationCapability("dotnet"), packageID: "package:toolchain/dotnet",
	}
	kotlinBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/kotlin-builder", capability: builderprotocol.ScopedObservationCapability("kotlin"), packageID: "package:toolchain/kotlinc",
	}
	gccBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/gcc-builder", capability: builderprotocol.ScopedObservationCapability("gcc"), packageID: "package:toolchain/gcc",
	}
	clangBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/clang-builder", capability: builderprotocol.ScopedObservationCapability("clang"), packageID: "package:toolchain/clang",
	}
	swiftBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/swift-builder", capability: builderprotocol.ScopedObservationCapability("swift"), packageID: "package:toolchain/swift",
	}
	zigBuilder := recordingScopedBuilderPackage{
		id: "xallet.io/zig-builder", capability: builderprotocol.ScopedObservationCapability("zig"), packageID: "package:toolchain/zig",
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetPlugin(toolchain)
	supervisor.SetPlugin(python)
	supervisor.SetPlugin(node)
	supervisor.SetPlugin(goBuilder)
	supervisor.SetPlugin(rustBuilder)
	supervisor.SetPlugin(javaBuilder)
	supervisor.SetPlugin(phpBuilder)
	supervisor.SetPlugin(bunBuilder)
	supervisor.SetPlugin(denoBuilder)
	supervisor.SetPlugin(perlBuilder)
	supervisor.SetPlugin(rubyBuilder)
	supervisor.SetPlugin(luaBuilder)
	supervisor.SetPlugin(dotnetBuilder)
	supervisor.SetPlugin(kotlinBuilder)
	supervisor.SetPlugin(gccBuilder)
	supervisor.SetPlugin(clangBuilder)
	supervisor.SetPlugin(swiftBuilder)
	supervisor.SetPlugin(zigBuilder)
	supervisor.packageSelectionMu.Lock()
	supervisor.activePluginManifests = map[string]PluginManifest{
		strings.ToLower(toolchain.id): {
			ID: toolchain.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{toolchain.capability},
		},
		strings.ToLower(python.id): {
			ID: python.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{python.capability},
		},
		strings.ToLower(node.id): {
			ID: node.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{node.capability},
		},
		strings.ToLower(goBuilder.id): {
			ID: goBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{goBuilder.capability},
		},
		strings.ToLower(rustBuilder.id): {
			ID: rustBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{rustBuilder.capability},
		},
		strings.ToLower(javaBuilder.id): {
			ID: javaBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{javaBuilder.capability},
		},
		strings.ToLower(phpBuilder.id): {
			ID: phpBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{phpBuilder.capability},
		},
		strings.ToLower(bunBuilder.id): {
			ID: bunBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{bunBuilder.capability},
		},
		strings.ToLower(denoBuilder.id): {
			ID: denoBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{denoBuilder.capability},
		},
		strings.ToLower(perlBuilder.id): {
			ID: perlBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{perlBuilder.capability},
		},
		strings.ToLower(rubyBuilder.id): {
			ID: rubyBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{rubyBuilder.capability},
		},
		strings.ToLower(luaBuilder.id): {
			ID: luaBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{luaBuilder.capability},
		},
		strings.ToLower(dotnetBuilder.id): {
			ID: dotnetBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{dotnetBuilder.capability},
		},
		strings.ToLower(kotlinBuilder.id): {
			ID: kotlinBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{kotlinBuilder.capability},
		},
		strings.ToLower(gccBuilder.id): {
			ID: gccBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{gccBuilder.capability},
		},
		strings.ToLower(clangBuilder.id): {
			ID: clangBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{clangBuilder.capability},
		},
		strings.ToLower(swiftBuilder.id): {
			ID: swiftBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{swiftBuilder.capability},
		},
		strings.ToLower(zigBuilder.id): {
			ID: zigBuilder.id, Version: "0.1.0", Roles: []PackageRole{PackageRoleBuilder},
			Kinds: []pluginprotocol.Kind{pluginprotocol.KindPackage}, Provides: []string{zigBuilder.capability},
		},
	}
	supervisor.compositionConfigured = true
	supervisor.packageSelectionMu.Unlock()

	packages, err := supervisor.ObserveBuilderPackages(context.Background(), time.Now().UTC(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(packages) != 18 || packages[0].ID != "package:toolchain/bun" || packages[1].ID != "package:toolchain/clang" || packages[2].ID != "package:toolchain/deno" || packages[3].ID != "package:toolchain/dotnet" || packages[4].ID != "package:toolchain/gcc" || packages[5].ID != "package:toolchain/go" || packages[6].ID != "package:toolchain/java" || packages[7].ID != "package:toolchain/kotlinc" || packages[8].ID != "package:toolchain/legacy" || packages[9].ID != "package:toolchain/lua" || packages[10].ID != "package:toolchain/node" || packages[11].ID != "package:toolchain/perl" || packages[12].ID != "package:toolchain/php" || packages[13].ID != "package:toolchain/python" || packages[14].ID != "package:toolchain/ruby" || packages[15].ID != "package:toolchain/rust" || packages[16].ID != "package:toolchain/swift" || packages[17].ID != "package:toolchain/zig" {
		t.Fatalf("expected observations from both Builder Packages: %+v", packages)
	}
	if packages[0].ObservedByPackageID != bunBuilder.id || packages[1].ObservedByPackageID != clangBuilder.id || packages[2].ObservedByPackageID != denoBuilder.id || packages[3].ObservedByPackageID != dotnetBuilder.id || packages[4].ObservedByPackageID != gccBuilder.id || packages[5].ObservedByPackageID != goBuilder.id || packages[6].ObservedByPackageID != javaBuilder.id || packages[7].ObservedByPackageID != kotlinBuilder.id || packages[8].ObservedByPackageID != toolchain.id || packages[9].ObservedByPackageID != luaBuilder.id || packages[10].ObservedByPackageID != node.id || packages[11].ObservedByPackageID != perlBuilder.id || packages[12].ObservedByPackageID != phpBuilder.id || packages[13].ObservedByPackageID != python.id || packages[14].ObservedByPackageID != rubyBuilder.id || packages[15].ObservedByPackageID != rustBuilder.id || packages[16].ObservedByPackageID != swiftBuilder.id || packages[17].ObservedByPackageID != zigBuilder.id {
		t.Fatalf("unexpected observation provenance: %+v", packages)
	}
}

func TestConfiguredCompositionDoesNotUseInProcessBuilderFallback(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-minimal", DisplayName: "Minimal"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	server.SetRuntimeComposition(RuntimeComposition{Configured: true, ID: "minimal"}, nil)
	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range inventory.Packages {
		if value.ID == "package:toolchain/go" {
			t.Fatalf("configured composition unexpectedly used in-process Builder fallback: %+v", value)
		}
	}
}

func TestConfiguredCompositionDoesNotDirectlyProbeServiceBuilderCandidates(t *testing.T) {
	catalog := NewCatalog([]Manifest{{
		ID: "acme-load", ServiceID: "acme", Name: "Acme", Capabilities: []string{"runtime.acme"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{Kind: DriverScriptedLoad, Binary: "definitely-not-installed-acme"}}},
	}})
	store, err := NewPersistentStore(HostDesktop, catalog, filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-service-builder", DisplayName: "Service Builder"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := NewServer(HostDesktop, catalog, store, supervisor)
	server.SetRuntimeComposition(RuntimeComposition{Configured: true, ID: "minimal"}, nil)
	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range inventory.Packages {
		if value.ID == "package:service/acme" {
			t.Fatalf("configured composition directly probed a service Builder candidate: %+v", value)
		}
	}
}

func TestRuntimeInventoryUsesStandalonePackageObserver(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-browser", DisplayName: "Browser"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetPlugin(recordingPackageObserver{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	managerFound := false
	builderFound := false
	for _, value := range inventory.Packages {
		if value.ID == "package:manager/browser/chrome" {
			if value.Name != "Chrome" || value.Roles[0] != PackageRoleManager || value.SourceKind != "browser" {
				t.Fatalf("unexpected standalone browser Manager record: %+v", value)
			}
			managerFound = true
		}
		if value.ID == "package:builder/browser-engine/chrome" {
			if !packageHasRole(value, PackageRoleBuilder) || value.SourceKind != "browser-engine" || !testStringPresent(value.Capabilities, "runtime.v8") {
				t.Fatalf("unexpected standalone browser Builder record: %+v", value)
			}
			builderFound = true
		}
	}
	if !managerFound || !builderFound || !hasRuntimeRelation(inventory.Relations, "package:manager/browser/chrome", "package:builder/browser-engine/chrome", "hosts") {
		t.Fatalf("standalone browser Manager/Builder observation was not included: packages=%+v relations=%+v", inventory.Packages, inventory.Relations)
	}
}

func TestConfiguredCompositionDoesNotUseKernelPackageFallback(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-no-package-fallback", DisplayName: "No Package Fallback"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	server.SetRuntimeComposition(RuntimeComposition{Configured: true, ID: "minimal"}, nil)
	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range inventory.Packages {
		if strings.EqualFold(value.SourceKind, "browser") || strings.Contains(strings.ToLower(value.ID), "/browser/") {
			t.Fatalf("configured composition unexpectedly used a kernel browser fallback: %+v", value)
		}
	}
}

func TestRuntimeInventoryUsesStandaloneInstallerManagerPackage(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-installer", DisplayName: "Installer"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetPlugin(recordingInstallerManagerPackage{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !hasRuntimePackage(inventory.Packages, "package:manager/homebrew", PackageRoleManager) {
		t.Fatalf("standalone installer Manager Package was not included: %+v", inventory.Packages)
	}
	if len(inventory.Installations) != 1 || inventory.Installations[0].ID != "package:homebrew/jq" || inventory.Installations[0].PackageID != "package:manager/homebrew" {
		t.Fatalf("standalone installer observations were not mapped: %+v", inventory.Installations)
	}
	foundRelation := false
	for _, relation := range inventory.Relations {
		if relation.From == "package:manager/homebrew" && relation.To == "package:homebrew/jq" && relation.Kind == "provides" {
			foundRelation = true
			break
		}
	}
	if !foundRelation {
		t.Fatalf("standalone installer relationship was not mapped: %+v", inventory.Relations)
	}
}

func TestRuntimeInventoryUsesStandaloneOCIManagerPackage(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-oci", DisplayName: "OCI"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetPlugin(recordingOCIPackage{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found HostRuntimePackage
	for _, value := range inventory.Packages {
		if value.ID == "package:oci/docker" {
			found = value
			break
		}
	}
	if found.RuntimeID != EngineDocker || !packageHasRole(found, PackageRoleManager) || !packageHasRole(found, PackageRoleBuilder) || found.SourceKind != "engine" {
		t.Fatalf("standalone OCI Manager Package was not mapped: %+v", found)
	}
}

func TestRuntimeInventoryUsesStandaloneVirtualizerOrganizerPackage(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.ControlPlane().Close()
	if _, err := store.ControlPlane().PutEntity(EntityInput{ID: "entity-virtualizer", DisplayName: "Virtualizer"}); err != nil {
		t.Fatal(err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetPlugin(recordingVirtualizerPackage{})
	server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
	inventory, err := server.PublishLocalRuntimeInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var found HostRuntimePackage
	for _, value := range inventory.Packages {
		if value.ID == "package:virtualization/qemu" {
			found = value
			break
		}
	}
	if found.SourceKind != "virtualization" || !packageHasRole(found, PackageRoleOrganizer) || packageHasRole(found, PackageRoleManager) {
		t.Fatalf("standalone virtualizer Organizer Package was not mapped: %+v", found)
	}
}
