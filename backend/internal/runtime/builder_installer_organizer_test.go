package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/installerprobe"
)

func (f *fakePackageAdapter) BuilderRecipes(_ context.Context, capability string) ([]installerprotocol.BuilderRecipe, error) {
	recipes := installerprobe.BuilderRecipesFor(capability)
	if len(recipes) == 0 {
		return nil, fmt.Errorf("no trusted installation recipe for %s", capability)
	}
	return recipes, nil
}

func TestBuilderInstallerOrganizerPlansKnownRecipeAndRequiresApproval(t *testing.T) {
	store, err := NewPersistentStore(HostDesktop, NewCatalog(nil), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	inventory.Packages = []HostRuntimePackage{{Schema: "xallet.runtime.package.v1", ID: packageManagerPackageID("homebrew"), Name: "Homebrew", Roles: []PackageRole{PackageRoleManager}, SourceKind: "installer", Capabilities: []string{"package.install"}, Ownership: "observed", Status: "available", ObservedAt: time.Now().UTC()}}
	inventory.Workers = nil
	inventory.Installations = nil
	inventory.Relations = nil
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("apply inventory: %v", err)
	}
	pocket, err := store.UpsertPocket(PocketInput{ID: "550e8400-e29b-41d4-a716-446655440002", Items: []PocketItemInput{
		{ID: "computer-builders", Kind: PocketItemOrganizer, Source: builderInstallerOrganizerID, DesiredStatus: "running", Configuration: map[string]any{"install": []any{"runtime.python>=3.12"}}},
		{ID: "worker", Kind: PocketItemWorker, Source: "worker", Organizer: "computer-builders", DesiredStatus: "running", Uses: PocketItemUses{Builders: []PocketBuilderRequirement{{Capability: "runtime.python", Version: ">=3.12"}}}},
	}})
	if err != nil {
		t.Fatalf("upsert pocket: %v", err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	adapter := &fakePackageAdapter{}
	supervisor.SetPackageAdapter(adapter)
	if err := supervisor.ReconcilePocket(context.Background(), pocket.PocketID); err != nil {
		t.Fatalf("reconcile installer: %v", err)
	}
	view, ok := store.GetPocketView(pocket.PocketID)
	if !ok {
		t.Fatal("missing pocket view")
	}
	state := organizerItemState(view, "computer-builders")
	if state.Status != StatusApprovalRequired || state.ApprovalAction != "install" || state.ApprovalStatus != OrganizerApprovalPending || adapter.installed {
		t.Fatalf("unexpected installer state=%+v installed=%t", state, adapter.installed)
	}
	worker := view.Loads[0]
	if observed, ok := store.Get(worker.LoadID); !ok || observed.Status != StatusApprovalRequired {
		t.Fatalf("dependent Item should remain gated by installer approval: %+v found=%t", observed, ok)
	}
}

func TestBuilderInstallerRejectsUnknownOrUnavailableRecipes(t *testing.T) {
	if _, ok := builderInstallDefinitionFor("runtime.elixir"); ok {
		t.Fatal("unexpected untrusted recipe")
	}
}

func TestInstallerManagerPackageRecognizesInstallerSources(t *testing.T) {
	tests := []struct {
		name       string
		sourceKind string
		manager    bool
		want       bool
	}{
		{name: "legacy installer", sourceKind: "installer", manager: true, want: true},
		{name: "language package manager", sourceKind: "package-manager", manager: true, want: true},
		{name: "unrelated manager", sourceKind: "browser", manager: true, want: false},
		{name: "non-manager package", sourceKind: "installer", manager: false, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			roles := []PackageRole{PackageRoleWorker}
			if test.manager {
				roles = []PackageRole{PackageRoleManager}
			}
			pkg := HostRuntimePackage{Roles: roles, SourceKind: test.sourceKind}
			if got := isInstallerManagerPackage(pkg); got != test.want {
				t.Fatalf("isInstallerManagerPackage() = %t, want %t for %+v", got, test.want, pkg)
			}
		})
	}
}

func TestBuilderInstallerPrefersRegistryScriptedLoadServiceForCustomBuilderPackage(t *testing.T) {
	service := Manifest{
		ID: "service-acme", ServiceID: "xallet.host.acme-cli", Name: "Acme CLI",
		Capabilities: []string{"runtime.acme-cli"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverScriptedLoad, Binary: "acme", Run: map[string]LoadScriptVariant{
				"darwin":  {Shell: LoadShellBash, Script: "brew install acme-cli"},
				"linux":   {Shell: LoadShellBash, Script: "curl -fsSL https://example.test/acme | sh"},
				"windows": {Shell: LoadShellPowerShell, Script: "winget install Acme.CLI"},
			},
		}}},
	}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{service}), filepath.Join(t.TempDir(), ".xallet", "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-main", DisplayName: "Main"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	plan, err := supervisor.planBuilderInstall(context.Background(), control, []PocketBuilderRequirement{{Capability: "runtime.acme-cli"}})
	if err != nil {
		t.Fatalf("plan custom service package: %v", err)
	}
	if len(plan) != 1 || plan[0].ServiceID != service.ServiceID || plan[0].Driver == nil || plan[0].Driver.Binary != "acme" {
		t.Fatalf("expected registry scripted-load service plan, got %+v", plan)
	}
	loadPlan, err := scriptedBuilderInstallPlan(plan[0].ServiceID, *plan[0].Driver)
	if err != nil || len(loadPlan.Tasks) != 1 || loadPlan.Tasks[0].Action != LoadTaskShellScript || loadPlan.Tasks[0].Approval != "approved" {
		t.Fatalf("expected approved platform script task, plan=%+v err=%v", loadPlan, err)
	}
}

func TestBuilderInstallerSelectsRegistryPackageInstallService(t *testing.T) {
	service := Manifest{
		ID: "service-jq", ServiceID: "xallet.host.jq", Name: "JQ Builder",
		Capabilities: []string{"runtime.jq"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverPackageInstall, ImplementationPackage: "xallet.io/installer-manager",
			Manager: "host", Package: "jq", Binary: "jq", Action: "install",
		}}},
	}
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog([]Manifest{service})), nil)
	planService, driver, found, err := supervisor.builderInstallServiceFor(PocketBuilderRequirement{Capability: "runtime.jq"})
	if err != nil {
		t.Fatalf("select package-install service: %v", err)
	}
	if !found || planService.ServiceID != service.ServiceID || driver == nil || driver.Kind != DriverPackageInstall || driver.Manager != "host" || driver.Package != "jq" {
		t.Fatalf("unexpected package-install service selection: service=%+v driver=%+v found=%t err=%v", planService, driver, found, err)
	}
}

func TestBuilderInstallerResolvesCapabilityDrivenPackageInstallThroughSelectedManager(t *testing.T) {
	service := Manifest{
		ID: "service-python", ServiceID: "xallet.host.python", Name: "Python Builder",
		Capabilities: []string{"runtime.python"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverPackageInstall, ImplementationPackage: "xallet.io/installer-manager",
			Manager: "host", Capability: "runtime.python", Binaries: []string{"python3", "python"}, Action: "install",
		}}},
	}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{service}), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-python", DisplayName: "Python"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	inventory, err := control.PublishLocalRuntimeInventory(nil)
	if err != nil {
		t.Fatalf("publish inventory: %v", err)
	}
	inventory.Packages = []HostRuntimePackage{{
		Schema: "xallet.runtime.package.v1", ID: packageManagerPackageID("homebrew"), Name: "Homebrew",
		Roles: []PackageRole{PackageRoleManager}, SourceKind: "installer", Capabilities: []string{"package.install"},
		Ownership: "observed", Status: "available", ObservedAt: time.Now().UTC(),
	}}
	inventory.Installations = nil
	inventory.Relations = nil
	if err := control.applyHostRuntimeInventory(inventory); err != nil {
		t.Fatalf("apply installer inventory: %v", err)
	}

	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	plugin := &recordingInstallerPlugin{
		recipes:         []installerprotocol.BuilderRecipe{{Capability: "runtime.python", Manager: "homebrew", Package: "python@3.12", Binary: "python3"}},
		verifySet:       true,
		verifyInstalled: false,
	}
	supervisor.SetPlugin(plugin)
	plan, err := supervisor.planBuilderInstall(context.Background(), control, []PocketBuilderRequirement{{Capability: "runtime.python"}})
	if err != nil {
		t.Fatalf("resolve capability-driven install: %v", err)
	}
	if len(plan) != 1 || plan[0].Driver == nil || plan[0].Driver.Package != "python@3.12" || plan[0].Driver.Manager != "homebrew" || plan[0].Driver.Binary != "python3" {
		t.Fatalf("installer recipe was not resolved into the declarative runner: %+v", plan)
	}
	if err := supervisor.executeBuilderInstallPlan(context.Background(), plan[0]); err != nil {
		t.Fatalf("execute resolved package install: %v", err)
	}
	if len(plugin.invocations) != 3 || plugin.invocations[0].Operation != pluginprotocol.OperationObserve ||
		plugin.invocations[1].Operation != pluginprotocol.OperationObserve || plugin.invocations[2].Operation != pluginprotocol.OperationApply {
		t.Fatalf("expected catalog, verify, and install through selected Manager Package, got %+v", plugin.invocations)
	}
}

func TestBuilderServiceCandidatesIncludePackageInstallServices(t *testing.T) {
	service := Manifest{
		ID: "service-jq", ServiceID: "xallet.host.jq", Name: "JQ Builder",
		Capabilities: []string{"runtime.jq"},
		Hosts: map[HostKind]HostTarget{HostDesktop: {Enabled: true, Driver: &Driver{
			Kind: DriverPackageInstall, ImplementationPackage: "xallet.io/installer-manager",
			Package: "jq", Binary: "jq",
		}}},
	}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{service}), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	candidates := store.ControlPlane().builderServiceCandidates()
	if len(candidates) != 1 || candidates[0].ID != service.ServiceID || candidates[0].Commands[0] != "jq" || candidates[0].Capabilities[0] != "runtime.jq" {
		t.Fatalf("package-install service was not exposed as a Builder candidate: %+v", candidates)
	}
}

func TestBuilderInstallerExecutesPackageInstallThroughSelectedManagerPackage(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	plugin := &recordingInstallerPlugin{verifySet: true, verifyInstalled: false}
	supervisor.SetPlugin(plugin)
	step := builderInstallPlan{
		Requirement: PocketBuilderRequirement{Capability: "runtime.jq"}, ServiceID: "xallet.host.jq",
		Driver: &Driver{
			Kind: DriverPackageInstall, ImplementationPackage: plugin.ID(), Manager: "homebrew",
			Package: "jq", Binary: "jq", Action: "install",
		},
	}
	if err := supervisor.executeBuilderInstallPlan(context.Background(), step); err != nil {
		t.Fatalf("execute package-install service: %v", err)
	}
	if len(plugin.invocations) != 2 || plugin.invocations[0].Operation != pluginprotocol.OperationObserve || plugin.invocations[1].Operation != pluginprotocol.OperationApply {
		t.Fatalf("expected verify and install through selected Manager Package, got %+v", plugin.invocations)
	}
	var request installerprotocol.Request
	if err := json.Unmarshal(plugin.invocations[1].Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Operation != installerprotocol.OperationInstall || request.Manager != "homebrew" || request.Package != "jq" || request.Binary != "jq" {
		t.Fatalf("unexpected package-install intent: %+v", request)
	}
}

func TestBuilderInstallerExecutesApprovedRegistryServiceScript(t *testing.T) {
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, NewStore(HostDesktop, NewCatalog(nil)), nil)
	step := builderInstallPlan{
		Requirement: PocketBuilderRequirement{Capability: "runtime.acme-cli"}, ServiceID: "xallet.host.acme-cli",
		Driver: &Driver{Kind: DriverScriptedLoad, Run: map[string]LoadScriptVariant{
			"default": {Shell: LoadShellSH, Script: "printf installed"},
		}},
	}
	if err := supervisor.executeBuilderInstallPlan(context.Background(), step); err != nil {
		t.Fatalf("execute approved service script: %v", err)
	}
}

func TestBuilderInstallerExecutesRegistryRunnerThroughSelectedWorkerPackage(t *testing.T) {
	service, err := registryToManifest(RegistryManifest{
		ID: "xallet.host.acme-cli", Name: "Acme CLI", Version: "0.1.0",
		Capabilities: []string{"runtime.acme-cli"},
		Runners: map[string]RegistryRunner{
			"desktop": {
				Driver: "scripted-load", Implementation: "xallet.io/script-runner",
				ImplementationVersion: "^0.1.0",
				Package:               "acme-cli",
				Run:                   map[string]LoadScriptVariant{"default": {Shell: LoadShellSH, Script: "printf installed"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("convert registry service: %v", err)
	}
	store, err := NewPersistentStore(HostDesktop, NewCatalog([]Manifest{service}), filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	defer store.ControlPlane().Close()
	control := store.ControlPlane()
	if _, err := control.PutEntity(EntityInput{ID: "entity-acme", DisplayName: "Acme"}); err != nil {
		t.Fatalf("put entity: %v", err)
	}
	if _, err := control.PublishLocalRuntimeInventory(nil); err != nil {
		t.Fatalf("publish inventory: %v", err)
	}

	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
	worker := &recordingWorkerPackage{}
	supervisor.SetPlugin(worker)
	if err := supervisor.ApplyPluginComposition(context.Background(), []PluginManifest{{
		ID: worker.ID(), Version: worker.Descriptor().Version, Protocol: pluginprotocol.Version,
		Roles: []PackageRole{PackageRoleWorker}, Kinds: []pluginprotocol.Kind{pluginprotocol.KindWorker},
		Surfaces: worker.Descriptor().Surfaces, Capabilities: worker.Descriptor().Capabilities,
	}}); err != nil {
		t.Fatalf("activate selected Worker composition: %v", err)
	}
	plan, err := supervisor.planBuilderInstall(context.Background(), control, []PocketBuilderRequirement{{Capability: "runtime.acme-cli"}})
	if err != nil {
		t.Fatalf("plan registry service: %v", err)
	}
	if len(plan) != 1 || plan[0].Driver == nil || plan[0].Driver.ImplementationPackage != worker.ID() || plan[0].Driver.TargetPackage != "acme-cli" {
		t.Fatalf("registry runner did not retain implementation and target Package identities: %+v", plan)
	}
	if err := supervisor.executeBuilderInstallPlan(context.Background(), plan[0]); err != nil {
		t.Fatalf("execute registry runner: %v", err)
	}
	if len(worker.invocations) != 1 {
		t.Fatalf("expected one selected Worker invocation, got %d", len(worker.invocations))
	}
	invocation := worker.invocations[0]
	if invocation.PackageID != worker.ID() || invocation.TargetPackageID != "acme-cli" || invocation.Driver == nil || invocation.Driver.Command != "sh" || len(invocation.Driver.Args) != 3 || invocation.Driver.Args[0] != "-eu" || invocation.Driver.Args[1] != "-c" {
		t.Fatalf("unexpected registry Worker invocation: %+v", invocation)
	}
}
