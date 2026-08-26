package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
	"github.com/akive/xallet/backend/sdk/installerprobe"
)

const builderInstallerOrganizerID = "xallet.builder-installer"

type builderInstallRecipe = installerprotocol.BuilderRecipe

type builderInstallDefinition struct {
	Capability string                 `json:"capability"`
	Recipes    []builderInstallRecipe `json:"recipes"`
}

type builderInstallPlan struct {
	Requirement PocketBuilderRequirement `json:"requirement"`
	ServiceID   string                   `json:"serviceId,omitempty"`
	Driver      *Driver                  `json:"driver,omitempty"`
	Recipe      *builderInstallRecipe    `json:"recipe,omitempty"`
}

// The built-in development catalogue lives in the public Installer Probe SDK
// and is queried through the same BuilderRecipeProvider seam as an Installer
// Manager Package. Registry scripted-load services remain preferred: they
// allow a publisher to supply explicit platform variants without letting a
// Pocket inject arbitrary host commands.

func isBuilderInstallerOrganizer(item PocketItem) bool {
	return strings.TrimSpace(item.Source) == builderInstallerOrganizerID ||
		strings.TrimSpace(item.Provider) == builderInstallerOrganizerID ||
		(item.Plugin != nil && strings.TrimSpace(item.Plugin.Source) == builderInstallerOrganizerID)
}

func isBuilderInstallerOrganizerInput(item PocketItemInput) bool {
	return strings.TrimSpace(item.Source) == builderInstallerOrganizerID ||
		strings.TrimSpace(item.Provider) == builderInstallerOrganizerID ||
		(item.Plugin != nil && strings.TrimSpace(item.Plugin.Source) == builderInstallerOrganizerID)
}

func builderInstallerRequirements(item PocketItem) ([]PocketBuilderRequirement, error) {
	raw, found := item.Configuration["install"]
	if !found {
		return nil, errors.New("builder Package installer requires configuration.install")
	}
	payload, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var requirements []PocketBuilderRequirement
	if err := json.Unmarshal(payload, &requirements); err != nil {
		return nil, err
	}
	if len(requirements) == 0 {
		return nil, errors.New("builder package installer requires at least one Builder requirement")
	}
	for index := range requirements {
		value, err := normalizePocketBuilderRequirement(requirements[index])
		if err != nil {
			return nil, err
		}
		requirements[index] = value
	}
	return requirements, nil
}

func (s *Supervisor) reconcilePocketBuilderInstaller(ctx context.Context, pocket PocketRecord, item PocketItem) error {
	state := pocketOrganizerItemState(pocket, item.ID)
	if item.DesiredStatus == string(StatusStopped) {
		if state.Status != StatusStopped {
			state.Status, state.Message, state.UpdatedAt = StatusStopped, "Builder Package installation is retained; no uninstall is performed", time.Now().UTC()
			_, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state)
			return err
		}
		return nil
	}
	requirements, err := builderInstallerRequirements(item)
	if err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "invalid builder package installer configuration: "+err.Error())
	}
	control := s.store.ControlPlane()
	if control == nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusBlocked, "Computer inventory is unavailable")
	}
	resolved, err := control.BuilderRequirementsRuntime(requirements)
	if err == nil && resolved.Status == "ready" {
		state.Status, state.Message, state.UpdatedAt = StatusRunning, "required Computer Builder Packages are already available", time.Now().UTC()
		state.Observation = PocketOrganizerObservation{DesiredCount: len(requirements), ReadyCount: len(requirements)}
		_, err = s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state)
		return err
	}
	plan, planErr := s.planBuilderInstall(ctx, control, requirements)
	if planErr != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusBlocked, planErr.Error())
	}
	payload, _ := json.Marshal(plan)
	digest := sha256.Sum256(payload)
	fingerprint := hex.EncodeToString(digest[:])
	organizer := pocketOrganizerFromItem(item)
	if organizerRequiresApproval(organizer) {
		if err := s.requirePocketOrganizerItemApproval(pocket, item.ID, state, fingerprint, "install"); err != nil {
			return err
		}
		updated, _ := s.store.GetPocketRecord(pocket.PocketID)
		state = pocketOrganizerItemState(updated, item.ID)
		if state.ApprovalStatus != OrganizerApprovalApproved {
			return nil
		}
	}
	for _, step := range plan {
		if err := s.executeBuilderInstallPlan(ctx, step); err != nil {
			return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "install "+step.Requirement.Capability+": "+err.Error())
		}
	}
	if _, err := control.PublishLocalRuntimeInventoryContext(ctx, s.engineInventory(ctx)); err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "refresh Computer inventory after installation: "+err.Error())
	}
	resolved, err = control.BuilderRequirementsRuntime(requirements)
	if err != nil || resolved.Status != "ready" {
		message := "installed packages but required Builder was not verified"
		if err != nil {
			message += ": " + err.Error()
		} else if resolved.Message != "" {
			message += ": " + resolved.Message
		}
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, message)
	}
	state.Status, state.Message, state.Fingerprint, state.UpdatedAt = StatusRunning, "required Computer Builder Packages installed and verified", fingerprint, time.Now().UTC()
	state.Observation = PocketOrganizerObservation{DesiredCount: len(requirements), ReadyCount: len(requirements)}
	_, err = s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state)
	return err
}

func (s *Supervisor) planBuilderInstall(ctx context.Context, control *ControlPlane, requirements []PocketBuilderRequirement) ([]builderInstallPlan, error) {
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, err
	}
	inventory, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return nil, err
	}
	installers := map[string]bool{}
	for _, pkg := range inventory.Computer.Packages {
		if isInstallerManagerPackage(pkg) {
			manager := packageManagerRouteKey(pkg.ID)
			if manager != "" {
				installers[manager] = true
			}
		}
	}
	plan := []builderInstallPlan{}
	seen := map[string]bool{}
	for _, requirement := range requirements {
		if service, driver, found, serviceErr := s.builderInstallServiceFor(requirement); serviceErr != nil {
			return nil, serviceErr
		} else if found {
			key := "service:" + service.ServiceID
			if !seen[key] {
				seen[key] = true
				plan = append(plan, builderInstallPlan{Requirement: requirement, ServiceID: service.ServiceID, Driver: driver})
			}
			continue
		}
		adapter := s.packageAdapterSnapshotLocked()
		provider, ok := adapter.(BuilderRecipeProvider)
		if !ok {
			return nil, fmt.Errorf("selected Installer Manager Package cannot provide Builder recipes")
		}
		recipes, recipeErr := provider.BuilderRecipes(ctx, requirement.Capability)
		if recipeErr != nil {
			return nil, recipeErr
		}
		var recipe *builderInstallRecipe
		for index := range recipes {
			if installers[packageManagerRouteKey(recipes[index].Manager)] {
				recipe = &recipes[index]
				break
			}
		}
		if recipe == nil {
			return nil, fmt.Errorf("no eligible installer Package for %s", requirement.Capability)
		}
		key := recipe.Manager + ":" + recipe.Package
		if seen[key] {
			continue
		}
		seen[key] = true
		selected := *recipe
		plan = append(plan, builderInstallPlan{Requirement: requirement, Recipe: &selected})
	}
	return plan, nil
}

func isInstallerManagerPackage(pkg HostRuntimePackage) bool {
	if !packageHasRole(pkg, PackageRoleManager) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(pkg.SourceKind)) {
	case "installer", "package-manager":
		return true
	default:
		return false
	}
}

// builderInstallServiceFor resolves the declarative install service a registry
// publisher supplied for a Builder Package capability. A service may provide multiple
// capabilities, but an ambiguous capability is rejected rather than selected
// by registry order.
func (s *Supervisor) builderInstallServiceFor(requirement PocketBuilderRequirement) (Manifest, *Driver, bool, error) {
	var selected Manifest
	var selectedDriver *Driver
	for _, service := range s.store.catalog.List() {
		if !builderInstallerProvides(service.Capabilities, requirement.Capability) {
			continue
		}
		target, supported := service.Hosts[s.host]
		if !supported || !target.Enabled || target.Driver == nil || target.Driver.Kind != DriverScriptedLoad {
			continue
		}
		if selectedDriver != nil {
			return Manifest{}, nil, false, fmt.Errorf("multiple scripted install services provide %s (%s, %s)", requirement.Capability, selected.ServiceID, service.ServiceID)
		}
		copy := *target.Driver
		copy.Run = cloneLoadScriptVariants(target.Driver.Run)
		copy.Tasks = append([]LoadTask(nil), target.Driver.Tasks...)
		selected, selectedDriver = service, &copy
	}
	return selected, selectedDriver, selectedDriver != nil, nil
}

func builderInstallerProvides(capabilities []string, target string) bool {
	for _, capability := range capabilities {
		if capability == target {
			return true
		}
	}
	return false
}

func (s *Supervisor) executeBuilderInstallPlan(ctx context.Context, step builderInstallPlan) error {
	if step.Driver != nil {
		plan, err := scriptedBuilderInstallPlan(step.ServiceID, *step.Driver)
		if err != nil {
			return err
		}
		state, err := ReconcileLoadPlan(ctx, plan, builderInstallerTaskAdapter{packages: s.packageAdapter, script: s.scriptTaskAdapter(), permission: s.OpenDisplayPermission})
		if err != nil {
			return err
		}
		if state.Status != LoadTaskReady {
			return fmt.Errorf("service %s is %s: %s", step.ServiceID, state.Status, state.Message)
		}
		return nil
	}
	if step.Recipe == nil {
		return errors.New("install plan has no service or recipe")
	}
	adapter := s.packageAdapterSnapshotLocked()
	return adapter.Install(ctx, step.Recipe.Manager, PocketPackage{Name: step.Recipe.Package, Binary: step.Recipe.Binary})
}

func scriptedBuilderInstallPlan(serviceID string, driver Driver) (LoadPlan, error) {
	tasks := append([]LoadTask(nil), driver.Tasks...)
	if len(driver.Run) > 0 {
		dependencies := make([]string, 0, len(tasks))
		used := map[string]bool{}
		for _, task := range tasks {
			dependencies = append(dependencies, task.ID)
			used[task.ID] = true
		}
		id := "run"
		for used[id] {
			id = "service-" + id
		}
		tasks = append(tasks, LoadTask{ID: id, Action: LoadTaskShellScript, DependsOn: dependencies, Run: cloneLoadScriptVariants(driver.Run)})
	}
	for index := range tasks {
		// The enclosing Organizer approval is the single explicit grant for the
		// exact service fingerprint. Tasks must not acquire a second implicit
		// approval boundary after that grant.
		tasks[index].Approval = "approved"
	}
	plan := LoadPlan{ID: serviceID, Name: serviceID, Kind: LoadKindTaskPlan, Desired: "ready", Tasks: tasks}
	if err := plan.Validate(); err != nil {
		return LoadPlan{}, err
	}
	return plan, nil
}

type builderInstallerTaskAdapter struct {
	packages   PackageAdapter
	script     LoadTaskAdapter
	permission func(context.Context, string) (string, error)
}

func (a builderInstallerTaskAdapter) Execute(ctx context.Context, task LoadTask) (LoadTaskResult, error) {
	if task.Action == LoadTaskShellScript {
		if a.script != nil {
			return a.script.Execute(ctx, task)
		}
		return (ScriptLoadTaskAdapter{}).Execute(ctx, task)
	}
	packages := a.packages
	if packages == nil {
		packages = UnavailablePackageAdapter{}
	}
	return (hostLoadTaskAdapter{Package: packages, Permission: a.permission}).Execute(ctx, task)
}

func builderInstallDefinitionFor(capability string) (builderInstallDefinition, bool) {
	recipes := installerprobe.BuilderRecipesFor(capability)
	if len(recipes) > 0 {
		return builderInstallDefinition{Capability: capability, Recipes: recipes}, true
	}
	return builderInstallDefinition{}, false
}
