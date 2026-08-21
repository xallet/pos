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
)

const layerInstallerOrganizerID = "xallet.layer-installer"

type layerInstallRecipe struct {
	Manager string `json:"manager"`
	Package string `json:"package"`
	Binary  string `json:"binary"`
}

type layerInstallDefinition struct {
	Capability string               `json:"capability"`
	Recipes    []layerInstallRecipe `json:"recipes"`
}

type layerInstallPlan struct {
	Requirement PocketBuilderRequirement `json:"requirement"`
	ServiceID   string                 `json:"serviceId,omitempty"`
	Driver      *Driver                `json:"driver,omitempty"`
	Recipe      *layerInstallRecipe    `json:"recipe,omitempty"`
}

// builtinLayerInstallDefinitions is the trusted built-in catalogue for the
// development runtime. It intentionally contains typed manager/package pairs
// as a compatibility fallback. Registry scripted-load services are preferred:
// they allow a publisher to supply explicit platform variants without letting a
// Pocket inject arbitrary host commands.
var builtinLayerInstallDefinitions = []layerInstallDefinition{
	{Capability: "runtime.python", Recipes: []layerInstallRecipe{{"homebrew", "python@3.12", "python3"}, {"apt", "python3", "python3"}, {"winget", "Python.Python.3.12", "python"}}},
	{Capability: "runtime.php", Recipes: []layerInstallRecipe{{"homebrew", "php", "php"}, {"apt", "php-cli", "php"}, {"winget", "PHP.PHP", "php"}}},
	{Capability: "runtime.perl", Recipes: []layerInstallRecipe{{"homebrew", "perl", "perl"}, {"apt", "perl", "perl"}}},
	{Capability: "runtime.node", Recipes: []layerInstallRecipe{{"homebrew", "node", "node"}, {"apt", "nodejs", "node"}, {"winget", "OpenJS.NodeJS", "node"}}},
	{Capability: "runtime.ruby", Recipes: []layerInstallRecipe{{"homebrew", "ruby", "ruby"}, {"apt", "ruby", "ruby"}}},
	{Capability: "runtime.java", Recipes: []layerInstallRecipe{{"homebrew", "openjdk", "java"}, {"apt", "default-jre", "java"}, {"winget", "EclipseAdoptium.Temurin.21.JRE", "java"}}},
	{Capability: "runtime.go", Recipes: []layerInstallRecipe{{"homebrew", "go", "go"}, {"apt", "golang-go", "go"}, {"winget", "GoLang.Go", "go"}}},
	{Capability: "build.go", Recipes: []layerInstallRecipe{{"homebrew", "go", "go"}, {"apt", "golang-go", "go"}, {"winget", "GoLang.Go", "go"}}},
	{Capability: "build.c", Recipes: []layerInstallRecipe{{"homebrew", "gcc", "gcc"}, {"apt", "build-essential", "gcc"}}},
	{Capability: "build.cpp", Recipes: []layerInstallRecipe{{"homebrew", "gcc", "g++"}, {"apt", "build-essential", "g++"}}},
	{Capability: "runtime.rust", Recipes: []layerInstallRecipe{{"homebrew", "rust", "rustc"}, {"apt", "rustc", "rustc"}}},
	{Capability: "build.rust", Recipes: []layerInstallRecipe{{"homebrew", "rust", "rustc"}, {"apt", "rustc", "rustc"}}},
}

func isLayerInstallerOrganizer(item PocketItem) bool {
	return strings.TrimSpace(item.Source) == layerInstallerOrganizerID ||
		strings.TrimSpace(item.Provider) == layerInstallerOrganizerID ||
		(item.Plugin != nil && strings.TrimSpace(item.Plugin.Source) == layerInstallerOrganizerID)
}

func isLayerInstallerOrganizerInput(item PocketItemInput) bool {
	return strings.TrimSpace(item.Source) == layerInstallerOrganizerID ||
		strings.TrimSpace(item.Provider) == layerInstallerOrganizerID ||
		(item.Plugin != nil && strings.TrimSpace(item.Plugin.Source) == layerInstallerOrganizerID)
}

func layerInstallerRequirements(item PocketItem) ([]PocketBuilderRequirement, error) {
	raw, found := item.Configuration["install"]
	if !found {
		return nil, errors.New("layer installer requires configuration.install")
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
		return nil, errors.New("layer installer requires at least one Layer requirement")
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

func (s *Supervisor) reconcilePocketLayerInstaller(ctx context.Context, pocket PocketRecord, item PocketItem) error {
	state := pocketOrganizerItemState(pocket, item.ID)
	if item.DesiredStatus == string(StatusStopped) {
		if state.Status != StatusStopped {
			state.Status, state.Message, state.UpdatedAt = StatusStopped, "Layer installation is retained; no uninstall is performed", time.Now().UTC()
			_, err := s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state)
			return err
		}
		return nil
	}
	requirements, err := layerInstallerRequirements(item)
	if err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "invalid Layer installer configuration: "+err.Error())
	}
	control := s.store.ControlPlane()
	if control == nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusBlocked, "Computer inventory is unavailable")
	}
	resolved, err := control.BuilderRequirementsRuntime(requirements)
	if err == nil && resolved.Status == "ready" {
		state.Status, state.Message, state.UpdatedAt = StatusRunning, "required Computer Layers are already available", time.Now().UTC()
		state.Observation = PocketOrganizerObservation{DesiredCount: len(requirements), ReadyCount: len(requirements)}
		_, err = s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state)
		return err
	}
	plan, planErr := s.planLayerInstall(control, requirements)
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
		if err := s.executeLayerInstallPlan(ctx, step); err != nil {
			return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "install "+step.Requirement.Capability+": "+err.Error())
		}
	}
	if _, err := control.PublishLocalRuntimeInventoryContext(ctx, s.engines.ProbeAll(ctx)); err != nil {
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "refresh Computer inventory after installation: "+err.Error())
	}
	for _, step := range plan {
		if step.Driver == nil || strings.TrimSpace(step.Driver.Binary) == "" {
			continue
		}
		service, found := s.store.catalog.GetByServiceID(step.ServiceID)
		if !found {
			continue
		}
		if err := control.RecordVerifiedServiceLayer(ctx, service.ServiceID, service.Capabilities, step.Driver.Binary); err != nil {
			return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, "verify service Layer "+step.Requirement.Capability+": "+err.Error())
		}
	}
	resolved, err = control.BuilderRequirementsRuntime(requirements)
	if err != nil || resolved.Status != "ready" {
		message := "installed packages but required Layer was not verified"
		if err != nil {
			message += ": " + err.Error()
		} else if resolved.Message != "" {
			message += ": " + resolved.Message
		}
		return s.setPocketOrganizerItemFailure(pocket, item.ID, StatusFailed, message)
	}
	state.Status, state.Message, state.Fingerprint, state.UpdatedAt = StatusRunning, "required Computer Layers installed and verified", fingerprint, time.Now().UTC()
	state.Observation = PocketOrganizerObservation{DesiredCount: len(requirements), ReadyCount: len(requirements)}
	_, err = s.store.SetPocketItemOrganizerState(pocket.PocketID, item.ID, state)
	return err
}

func (s *Supervisor) planLayerInstall(control *ControlPlane, requirements []PocketBuilderRequirement) ([]layerInstallPlan, error) {
	identity, err := s.store.LocalIdentity()
	if err != nil {
		return nil, err
	}
	inventory, err := control.GetHostRuntimeInventory(identity.NodeID)
	if err != nil {
		return nil, err
	}
	installers := map[string]bool{}
	for _, manager := range inventory.Computer.Managers {
		if manager.ManagerType == "installer" {
			installers[strings.TrimPrefix(manager.ID, "manager:")] = true
		}
	}
	plan := []layerInstallPlan{}
	seen := map[string]bool{}
	for _, requirement := range requirements {
		if service, driver, found, serviceErr := s.layerInstallServiceFor(requirement); serviceErr != nil {
			return nil, serviceErr
		} else if found {
			key := "service:" + service.ServiceID
			if !seen[key] {
				seen[key] = true
				plan = append(plan, layerInstallPlan{Requirement: requirement, ServiceID: service.ServiceID, Driver: driver})
			}
			continue
		}
		definition, found := layerInstallDefinitionFor(requirement.Capability)
		if !found {
			return nil, fmt.Errorf("no trusted installation recipe for %s", requirement.Capability)
		}
		var recipe *layerInstallRecipe
		for index := range definition.Recipes {
			if installers[definition.Recipes[index].Manager] {
				recipe = &definition.Recipes[index]
				break
			}
		}
		if recipe == nil {
			return nil, fmt.Errorf("no eligible installer Manager for %s", requirement.Capability)
		}
		key := recipe.Manager + ":" + recipe.Package
		if seen[key] {
			continue
		}
		seen[key] = true
		selected := *recipe
		plan = append(plan, layerInstallPlan{Requirement: requirement, Recipe: &selected})
	}
	return plan, nil
}

// layerInstallServiceFor resolves the declarative install service a registry
// publisher supplied for a Layer capability. A service may provide multiple
// capabilities, but an ambiguous capability is rejected rather than selected
// by registry order.
func (s *Supervisor) layerInstallServiceFor(requirement PocketBuilderRequirement) (Manifest, *Driver, bool, error) {
	var selected Manifest
	var selectedDriver *Driver
	for _, service := range s.store.catalog.List() {
		if !layerInstallerProvides(service.Capabilities, requirement.Capability) {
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

func layerInstallerProvides(capabilities []string, target string) bool {
	for _, capability := range capabilities {
		if capability == target {
			return true
		}
	}
	return false
}

func (s *Supervisor) executeLayerInstallPlan(ctx context.Context, step layerInstallPlan) error {
	if step.Driver != nil {
		plan, err := scriptedLayerInstallPlan(step.ServiceID, *step.Driver)
		if err != nil {
			return err
		}
		state, err := ReconcileLoadPlan(ctx, plan, layerInstallerTaskAdapter{packages: s.packageAdapter})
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
	adapter := s.packageAdapter
	if adapter == nil {
		adapter = HostPackageAdapter{}
	}
	return adapter.Install(ctx, step.Recipe.Manager, PocketPackage{Name: step.Recipe.Package, Binary: step.Recipe.Binary})
}

func scriptedLayerInstallPlan(serviceID string, driver Driver) (LoadPlan, error) {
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

type layerInstallerTaskAdapter struct {
	packages PackageAdapter
}

func (a layerInstallerTaskAdapter) Execute(ctx context.Context, task LoadTask) (LoadTaskResult, error) {
	if task.Action == LoadTaskShellScript {
		return (ScriptLoadTaskAdapter{}).Execute(ctx, task)
	}
	return (hostLoadTaskAdapter{Package: a.packages}).Execute(ctx, task)
}

func layerInstallDefinitionFor(capability string) (layerInstallDefinition, bool) {
	for _, definition := range builtinLayerInstallDefinitions {
		if definition.Capability == capability {
			return definition, true
		}
	}
	return layerInstallDefinition{}, false
}
