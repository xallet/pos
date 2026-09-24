package runtime

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	packagekernel "github.com/akive/xallet/backend/kernel"
	"github.com/akive/xallet/backend/protocol/plugin"
)

// isExternalVMHypervisor identifies virtualizer actions that are completed by
// an external command instead of a supervised in-process VM handle.
func isExternalVMHypervisor(hypervisor VMHypervisor) bool {
	switch hypervisor {
	case HypervisorDeployCommand, HypervisorUTM:
		return true
	default:
		return false
	}
}

// VirtualizerCommand is the normalized command an external virtualizer
// provider receives. The adapter chooses provider mechanics; xalletd still
// owns desired state, authorization, working directory, and observation.
type VirtualizerCommand struct {
	Binary string
	Args   []string
}

// VirtualizerAdapter is the neutral command driver for an explicitly declared
// deploy-command Item. Provider-specific behavior belongs in a separate
// VirtualizerComponent, not in xalletd.
type VirtualizerAdapter interface {
	ID() string
	DeployCommand(Driver) (VirtualizerCommand, error)
	RemoveCommand(Driver) (VirtualizerCommand, error)
}

type VirtualizerAdapterRegistry struct {
	adapters map[string]VirtualizerAdapter
}

func NewVirtualizerAdapterRegistry(adapters ...VirtualizerAdapter) *VirtualizerAdapterRegistry {
	registry := &VirtualizerAdapterRegistry{
		adapters: make(map[string]VirtualizerAdapter, len(adapters)),
	}
	for _, adapter := range adapters {
		if adapter == nil || strings.TrimSpace(adapter.ID()) == "" {
			continue
		}
		registry.adapters[strings.ToLower(strings.TrimSpace(adapter.ID()))] = adapter
	}
	return registry
}

func (r *VirtualizerAdapterRegistry) Get(id string) (VirtualizerAdapter, bool) {
	if r == nil {
		return nil, false
	}
	adapter, ok := r.adapters[strings.ToLower(strings.TrimSpace(id))]
	return adapter, ok
}

type GenericVirtualizerAdapter struct{}

func (GenericVirtualizerAdapter) ID() string { return "generic" }

func (GenericVirtualizerAdapter) DeployCommand(driver Driver) (VirtualizerCommand, error) {
	return configuredVirtualizerCommand(driver.Command, driver.Args, "deploy")
}

func (GenericVirtualizerAdapter) RemoveCommand(driver Driver) (VirtualizerCommand, error) {
	return configuredVirtualizerCommand(driver.RemoveCommand, driver.RemoveArgs, "remove")
}

func configuredVirtualizerCommand(command string, args []string, action string) (VirtualizerCommand, error) {
	fields := strings.Fields(strings.TrimSpace(command))
	if len(fields) == 0 {
		return VirtualizerCommand{}, fmt.Errorf("virtualizer %s command is not configured", action)
	}
	if len(args) > 0 {
		fields = append(fields, args...)
	}
	return VirtualizerCommand{Binary: fields[0], Args: append([]string(nil), fields[1:]...)}, nil
}

func (s *Supervisor) SetVirtualizerAdapters(registry *VirtualizerAdapterRegistry) {
	if registry == nil {
		registry = NewVirtualizerAdapterRegistry()
	}
	s.reconcileMu.Lock()
	s.virtualizers = registry
	s.reconcileMu.Unlock()
}

func (s *Supervisor) virtualizerAdapter(driver *Driver) (VirtualizerAdapter, error) {
	provider := strings.TrimSpace(driver.Provider)
	if provider == "" {
		provider = "generic"
	}
	if adapter, ok := s.virtualizers.Get(provider); ok {
		return adapter, nil
	}
	if adapter, ok := s.virtualizers.Get("generic"); ok {
		return adapter, nil
	}
	return nil, fmt.Errorf("virtualizer adapter %q is unavailable", provider)
}

func (s *Supervisor) virtualizerComponent(driver *Driver) (VirtualizerComponent, bool) {
	if driver == nil || s.plugins == nil {
		return nil, false
	}
	componentID := strings.TrimSpace(driver.ImplementationPackage)
	if componentID == "" {
		componentID = strings.TrimSpace(driver.Component)
	}
	provider := strings.TrimSpace(driver.Provider)

	// An explicit composition is authoritative. The plugin registry retains
	// stopped instances so their lifecycle state and diagnostics remain
	// observable; do not let that retained instance become an execution path
	// after its manifest has been removed from the active composition.
	s.packageSelectionMu.RLock()
	configured := s.compositionConfigured
	active := make(map[string]PluginManifest, len(s.activePluginManifests))
	for id, manifest := range s.activePluginManifests {
		active[id] = manifest
	}
	s.packageSelectionMu.RUnlock()
	if configured {
		selected := PluginManifest{}
		found := false
		for _, manifest := range active {
			if !packageRolePresent(manifest.EffectiveRoles(), PackageRoleOrganizer) {
				continue
			}
			if componentID != "" && strings.EqualFold(strings.TrimSpace(manifest.ID), componentID) {
				selected, found = manifest, true
				break
			}
			if componentID == "" && provider != "" && strings.EqualFold(strings.TrimSpace(manifest.Provider), provider) {
				selected, found = manifest, true
				break
			}
		}
		if !found {
			return nil, false
		}
		component, ok := s.plugins.GetVersion(selected.ID, driver.PluginVersion)
		if !ok {
			return nil, false
		}
		virtualizer, ok := component.(VirtualizerComponent)
		return virtualizer, ok
	}

	if componentID != "" {
		if component, ok := s.plugins.GetVersion(componentID, driver.PluginVersion); ok {
			virtualizer, ok := component.(VirtualizerComponent)
			return virtualizer, ok
		}
	}
	component, ok := s.plugins.GetVersion(provider, driver.PluginVersion)
	virtualizer, virtualizerOK := component.(VirtualizerComponent)
	return virtualizer, ok && virtualizerOK
}

func (s *Supervisor) runVirtualizerCommand(ctx context.Context, load Manifest, driver *Driver, command VirtualizerCommand, action string) (State, error) {
	if strings.TrimSpace(command.Binary) == "" {
		err := fmt.Errorf("virtualizer %s command is empty", action)
		return s.store.SetStatus(load.ID, StatusFailed, err.Error()), err
	}
	directory := s.root
	if strings.TrimSpace(driver.CWD) != "" {
		directory = filepath.Join(s.root, driver.CWD)
	}
	s.store.SetStatus(load.ID, StatusStarting, action+" virtualizer "+driver.Provider)
	out, err := s.runner.Run(ctx, directory, driver.Environment, command.Binary, command.Args...)
	if len(out) > 0 {
		s.store.AppendLog(load.ID, "%s", out)
	}
	if err != nil {
		s.store.AppendLog(load.ID, "%s failed: %v", action, err)
		return s.store.SetStatus(load.ID, StatusFailed, err.Error()), err
	}
	return s.store.SetStatus(load.ID, StatusRunning, "virtualizer deployment accepted"), nil
}

func (s *Supervisor) startVirtualizerLoad(ctx context.Context, load Manifest, driver *Driver) (State, error) {
	if component, ok := s.virtualizerComponent(driver); ok {
		result, err := component.Apply(ctx, load, driver)
		return s.finishVirtualizerComponent(load, result, err, "deploy")
	}
	if s.virtualizerPackage != nil {
		result, err := s.virtualizerPackage.Deploy(ctx, load, driver)
		return s.finishVirtualizerPackage(load, result, err, "deploy")
	}
	if !s.allowVirtualizerFallback.Load() {
		err := fmt.Errorf("virtualizer Organizer Package is not selected")
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	provider := strings.ToLower(strings.TrimSpace(driver.Provider))
	if strings.TrimSpace(driver.Component) != "" && strings.TrimSpace(driver.Command) == "" {
		err := fmt.Errorf("virtualizer plugin %q requires an installed plugin or an explicit command", driver.Component)
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	if provider != "" && provider != "generic" && strings.TrimSpace(driver.Command) == "" {
		err := fmt.Errorf("virtualizer provider %q requires an installed external plugin or an explicit command", provider)
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	adapter, err := s.virtualizerAdapter(driver)
	if err != nil {
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	command, err := adapter.DeployCommand(*driver)
	if err != nil {
		return s.store.SetStatus(load.ID, StatusFailed, err.Error()), err
	}
	return s.runVirtualizerCommand(ctx, load, driver, command, "deploy")
}

func (s *Supervisor) stopVirtualizerLoad(ctx context.Context, load Manifest, driver *Driver) (State, error) {
	if component, ok := s.virtualizerComponent(driver); ok {
		result, err := component.Remove(ctx, load, driver)
		if err != nil && strings.TrimSpace(driver.RemoveCommand) == "" && strings.TrimSpace(driver.Project) == "" {
			// A component may be deploy-only. Preserve the desired-state
			// semantics used by the generic command driver.
			s.store.SetDesiredStatus(load.ID, StatusStopped)
			return s.store.SetStatus(load.ID, StatusStopped, err.Error()), nil
		}
		return s.finishVirtualizerComponent(load, result, err, "remove")
	}
	if s.virtualizerPackage != nil {
		result, err := s.virtualizerPackage.Remove(ctx, load, driver)
		if err != nil && strings.TrimSpace(driver.RemoveCommand) == "" {
			s.store.SetDesiredStatus(load.ID, StatusStopped)
			return s.store.SetStatus(load.ID, StatusStopped, err.Error()), nil
		}
		state, removeErr := s.finishVirtualizerPackage(load, result, err, "remove")
		if removeErr != nil {
			return state, removeErr
		}
		return s.store.SetStatus(load.ID, StatusStopped, "virtualizer deployment removed"), nil
	}
	if !s.allowVirtualizerFallback.Load() {
		s.store.SetDesiredStatus(load.ID, StatusStopped)
		err := fmt.Errorf("virtualizer Organizer Package is not selected")
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	adapter, err := s.virtualizerAdapter(driver)
	if err != nil {
		return s.store.SetStatus(load.ID, StatusUnsupported, err.Error()), err
	}
	command, err := adapter.RemoveCommand(*driver)
	if err != nil {
		// A provider may intentionally be deploy-only. Stopping the Xallet Load
		// still removes desired state without pretending the remote deployment
		// was deleted.
		s.store.SetDesiredStatus(load.ID, StatusStopped)
		return s.store.SetStatus(load.ID, StatusStopped, err.Error()), nil
	}
	state, runErr := s.runVirtualizerCommand(ctx, load, driver, command, "remove")
	if runErr != nil {
		return state, runErr
	}
	return s.store.SetStatus(load.ID, StatusStopped, "virtualizer deployment removed"), nil
}

func (s *Supervisor) finishVirtualizerPackage(load Manifest, result pluginprotocol.Result, err error, action string) (State, error) {
	if err != nil {
		return s.finishVirtualizerComponent(load, result, err, action)
	}
	if action == "deploy" && strings.EqualFold(strings.TrimSpace(result.Status), "completed") {
		s.store.SetDesiredStatus(load.ID, StatusStopped)
		message := firstNonEmpty(result.Message, "one-shot virtualizer action completed")
		return s.store.SetStatus(load.ID, StatusStopped, message), nil
	}
	return s.finishVirtualizerComponent(load, result, nil, action)
}

func (s *Supervisor) finishVirtualizerComponent(load Manifest, result pluginprotocol.Result, err error, action string) (State, error) {
	if strings.TrimSpace(result.Output) != "" {
		s.store.AppendLog(load.ID, "%s", result.Output)
	}
	if err != nil {
		s.store.AppendLog(load.ID, "%s component failed: %v", action, err)
		return s.store.SetStatus(load.ID, StatusFailed, err.Error()), err
	}
	status := StatusRunning
	message := "virtualizer component accepted deployment"
	if action == "remove" {
		status = StatusStopped
		message = "virtualizer component removed deployment"
	}
	if strings.TrimSpace(result.Message) != "" {
		message = result.Message
	}
	return s.store.SetStatus(load.ID, status, message), nil
}

func (s *Supervisor) reconcileVirtualizerLoad(ctx context.Context, load Manifest, driver *Driver, state State) {
	if state.DesiredStatus == StatusStopped {
		if state.Status != StatusStopped {
			_, _ = s.stopVirtualizerLoad(ctx, load, driver)
		}
		return
	}
	if state.Status == StatusRunning {
		return
	}
	decision, err := packagekernel.ReconcileWorker(s.workerReconciliationInput(load, state, false))
	if err != nil {
		s.store.SetStatus(load.ID, StatusFailed, "invalid Worker recovery state")
		return
	}
	if decision.Action == packagekernel.WorkerReconcileWait || decision.Action == packagekernel.WorkerReconcileFail {
		if decision.Action == packagekernel.WorkerReconcileFail {
			s.store.SetStatus(load.ID, StatusFailed, decision.Message)
		}
		return
	}
	if decision.Action != packagekernel.WorkerReconcileStart && decision.Action != packagekernel.WorkerReconcileRestart {
		return
	}
	if _, err := s.startVirtualizerLoad(ctx, load, driver); err != nil {
		s.scheduleRestart(load, "deploy virtualizer: "+err.Error())
	}
}
