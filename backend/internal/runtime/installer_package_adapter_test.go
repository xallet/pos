package runtime

import (
	"context"
	"encoding/json"
	"testing"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingInstallerPlugin struct {
	id              string
	invocations     []PluginInvocation
	recipes         []installerprotocol.BuilderRecipe
	catalogManagers []string
	verifySet       bool
	verifyInstalled bool
}

func (p *recordingInstallerPlugin) ID() string {
	if p.id != "" {
		return p.id
	}
	return "xallet.io/installer-manager"
}

func (p *recordingInstallerPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles:        []string{"manager"},
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve},
	}
}

func (p *recordingInstallerPlugin) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingInstallerPlugin) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingInstallerPlugin) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var request installerprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	if request.Operation == installerprotocol.OperationCatalog {
		p.catalogManagers = append(p.catalogManagers, request.Manager)
	}
	installed := request.Operation == installerprotocol.OperationInstall
	if request.Operation == installerprotocol.OperationVerify && (!p.verifySet || p.verifyInstalled) {
		installed = true
	}
	payload, _ := json.Marshal(installerprotocol.Response{
		Protocol: installerprotocol.Version, RequestID: request.RequestID, OK: true,
		Installed: installed,
		Recipes:   p.recipes,
	})
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestPackageInstallerAdapterUsesTypedManagerBoundary(t *testing.T) {
	plugin := &recordingInstallerPlugin{}
	adapter := newPackageInstallerAdapter(plugin, plugin.ID())
	if adapter == nil {
		t.Fatal("expected Package-backed installer adapter")
	}
	installed, err := adapter.Verify(context.Background(), "homebrew", "python@3.12", "python3")
	if err != nil || !installed {
		t.Fatalf("verify through installer Package: installed=%t err=%v", installed, err)
	}
	if err := adapter.Install(context.Background(), "homebrew", PocketPackage{Name: "python@3.12", Binary: "python3"}); err != nil {
		t.Fatalf("install through installer Package: %v", err)
	}
	if len(plugin.invocations) != 2 || plugin.invocations[0].Operation != pluginprotocol.OperationObserve || plugin.invocations[1].Operation != pluginprotocol.OperationApply {
		t.Fatalf("unexpected installer Package operations: %+v", plugin.invocations)
	}
	var request installerprotocol.Request
	if err := json.Unmarshal(plugin.invocations[1].Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Manager != "homebrew" || request.Package != "python@3.12" || request.Binary != "python3" {
		t.Fatalf("unexpected typed installer intent: %+v", request)
	}
}

func TestConfiguredInstallerManagerPackageReplacesHostAdapter(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	plugin := &recordingInstallerPlugin{}
	supervisor.plugins.Register(plugin)
	manifest := PluginManifest{
		ID: plugin.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityObserve},
		Provides:     []string{"package.install.action"},
	}
	supervisor.configurePackageManagerPackagesLocked([]PluginManifest{manifest})
	if _, ok := supervisor.packageAdapter.(*packageInstallerAdapter); !ok {
		t.Fatalf("selected installer Manager did not replace host adapter: %T", supervisor.packageAdapter)
	}
	supervisor.configurePackageManagerPackagesLocked(nil)
	if _, ok := supervisor.packageAdapter.(UnavailablePackageAdapter); !ok {
		t.Fatalf("removed installer Manager did not restore unavailable action state: %T", supervisor.packageAdapter)
	}
}

func TestConfiguredPackageSelectionUsesKernelResolution(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	first := &recordingInstallerPlugin{id: "xallet.io/zzz-installer"}
	second := &recordingInstallerPlugin{id: "xallet.io/aaa-installer"}
	supervisor.plugins.Register(first)
	supervisor.plugins.Register(second)
	manifests := []PluginManifest{
		{
			ID: second.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
			Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
			Provides: []string{"package.install.action"},
		},
		{
			ID: first.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
			Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager},
			Provides: []string{"package.install.action"},
		},
	}

	supervisor.configurePackageManagerPackagesLocked(manifests)
	adapter, ok := supervisor.packageAdapter.(*packageInstallerAdapter)
	if !ok {
		t.Fatalf("selected installer Manager did not produce a Package adapter: %T", supervisor.packageAdapter)
	}
	if adapter.packageID != second.ID() {
		t.Fatalf("kernel did not select deterministic Package provider: got %q want %q", adapter.packageID, second.ID())
	}
}

func TestScopedPackageManagerSelectionUsesIndependentPackages(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	generic := &recordingInstallerPlugin{id: "xallet.io/installer-manager"}
	npm := &recordingInstallerPlugin{id: "xallet.io/npm-manager"}
	supervisor.plugins.Register(generic)
	supervisor.plugins.Register(npm)
	npm.recipes = []installerprotocol.BuilderRecipe{{Capability: "runtime.node", Manager: "npm", Package: "typescript", Binary: "tsc"}}
	supervisor.configurePackageManagerPackagesLocked([]PluginManifest{
		{ID: generic.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager}, Provides: []string{"package.install.action"}},
		{ID: npm.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version, Roles: []PackageRole{PackageRoleManager}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindManager}, Provides: []string{"package.install.action.npm"}},
	})
	router, ok := supervisor.packageAdapter.(*packageManagerRouter)
	if !ok {
		t.Fatalf("scoped Manager Packages did not produce a router: %T", supervisor.packageAdapter)
	}
	if err := router.Install(context.Background(), " NPM ", PocketPackage{Name: "typescript"}); err != nil {
		t.Fatal(err)
	}
	if err := router.Install(context.Background(), "brew", PocketPackage{Name: "jq"}); err != nil {
		t.Fatal(err)
	}
	if len(npm.invocations) != 1 || len(generic.invocations) != 1 {
		t.Fatalf("native manager operations were not routed independently: npm=%+v generic=%+v", npm.invocations, generic.invocations)
	}
	var npmRequest installerprotocol.Request
	if err := json.Unmarshal(npm.invocations[0].Intent, &npmRequest); err != nil {
		t.Fatal(err)
	}
	if npmRequest.Manager != "npm" || npmRequest.Package != "typescript" {
		t.Fatalf("unexpected scoped Manager intent: %+v", npmRequest)
	}
	var genericRequest installerprotocol.Request
	if err := json.Unmarshal(generic.invocations[0].Intent, &genericRequest); err != nil {
		t.Fatal(err)
	}
	if genericRequest.Manager != "homebrew" || genericRequest.Package != "jq" {
		t.Fatalf("unexpected canonical fallback Manager intent: %+v", genericRequest)
	}
	recipes, err := router.BuilderRecipes(context.Background(), "runtime.node")
	if err != nil || len(recipes) != 1 || recipes[0].Manager != "npm" || len(npm.catalogManagers) != 1 || npm.catalogManagers[0] != "npm" {
		t.Fatalf("scoped Manager recipe catalogue was not routed: recipes=%+v catalogs=%+v err=%v", recipes, npm.catalogManagers, err)
	}
}
