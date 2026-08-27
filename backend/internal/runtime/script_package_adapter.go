package runtime

import (
	"context"
	"fmt"
	"strings"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

const scriptRunnerPackageID = "xallet.io/script-runner"

type scriptTaskPackageAdapter struct {
	plugin              PluginInvoker
	packageID           string
	publishWorkerEvents func(Manifest, pluginprotocol.Result)
}

type scriptCommandPackageAdapter interface {
	ExecuteCommand(context.Context, Manifest, string, string) (string, error)
}

func newScriptTaskPackageAdapter(plugin PluginInvoker, packageID string, publishers ...func(Manifest, pluginprotocol.Result)) LoadTaskAdapter {
	if plugin == nil || strings.TrimSpace(packageID) == "" {
		return nil
	}
	var publish func(Manifest, pluginprotocol.Result)
	if len(publishers) > 0 {
		publish = publishers[0]
	}
	return scriptTaskPackageAdapter{plugin: plugin, packageID: packageID, publishWorkerEvents: publish}
}

func (a scriptTaskPackageAdapter) Execute(ctx context.Context, task LoadTask) (LoadTaskResult, error) {
	if task.Action != LoadTaskShellScript {
		return LoadTaskResult{Status: LoadTaskBlocked, Message: "script Worker Package can execute only shell tasks"}, nil
	}
	if task.Approval == "required" {
		return LoadTaskResult{Status: LoadTaskApprovalRequired, Message: "script execution requires explicit approval"}, nil
	}
	platform := currentHostPlatform()
	variant, ok := selectLoadScript(task, platform)
	if !ok || strings.TrimSpace(variant.Script) == "" {
		return LoadTaskResult{Status: LoadTaskBlocked, Message: "no script variant is available for " + platform}, nil
	}
	command, args, err := loadShellCommand(variant.Shell, variant.Script)
	if err != nil {
		return LoadTaskResult{Status: LoadTaskBlocked, Message: err.Error()}, nil
	}
	loadID := "load-task:" + firstNonEmpty(task.ID, "script")
	invocation := PluginInvocation{
		Operation:         pluginprotocol.OperationApply,
		Kind:              pluginprotocol.KindWorker,
		PackageID:         a.packageID,
		TargetPackageID:   strings.TrimSpace(task.Package),
		ApprovalID:        firstNonEmpty(task.Approval, loadID),
		Load:              Manifest{ID: loadID, ItemID: a.packageID},
		Driver:            &Driver{Command: command, Args: args, Component: "load-plan"},
		CapabilityContext: []string{"worker.local-script"},
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleWorker)
	if err != nil {
		return LoadTaskResult{Status: LoadTaskFailed, Message: "script Worker Package admission failed"}, nil
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if a.publishWorkerEvents != nil {
		a.publishWorkerEvents(Manifest{ID: loadID, ItemID: a.packageID}, result)
	}
	if err != nil {
		return LoadTaskResult{Status: LoadTaskFailed, Message: "script Worker Package failed"}, nil
	}
	return LoadTaskResult{Status: LoadTaskReady, Message: firstNonEmpty(result.Message, "script Worker completed")}, nil
}

// ExecuteCommand sends a declared host command through the selected Script
// Worker Package. It is used for lifecycle commands that are part of a
// container declaration; xalletd owns admission and lifecycle ordering while
// the Worker owns shell execution and native output.
func (a scriptTaskPackageAdapter) ExecuteCommand(ctx context.Context, load Manifest, stage, command string) (string, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", fmt.Errorf("%s command is empty", stage)
	}
	shell, args, err := loadShellCommand(LoadShellAuto, command)
	if err != nil {
		return "", err
	}
	requestID := "devcontainer:" + firstNonEmpty(load.ID, "load") + ":" + firstNonEmpty(stage, "command")
	invocation := PluginInvocation{
		Operation:         pluginprotocol.OperationApply,
		Kind:              pluginprotocol.KindWorker,
		PackageID:         a.packageID,
		WorkerID:          load.WorkerID,
		ApprovalID:        requestID,
		Load:              Manifest{ID: requestID, ServiceID: load.ServiceID, ItemID: a.packageID},
		Driver:            &Driver{Command: shell, Args: args, Component: "devcontainer"},
		CapabilityContext: []string{"worker.local-script", "worker.devcontainer.lifecycle"},
	}
	invocation, err = admitPackageInvocation(invocation, a.plugin, packageprotocol.RoleWorker)
	if err != nil {
		return "", fmt.Errorf("script Worker Package admission failed: %w", err)
	}
	result, err := a.plugin.Invoke(ctx, invocation)
	if a.publishWorkerEvents != nil {
		a.publishWorkerEvents(invocation.Load, result)
	}
	if err != nil {
		return "", fmt.Errorf("script Worker Package failed: %w", err)
	}
	return result.Output, nil
}

var _ scriptCommandPackageAdapter = scriptTaskPackageAdapter{}

type unavailableScriptTaskAdapter struct{}

func (unavailableScriptTaskAdapter) Execute(context.Context, LoadTask) (LoadTaskResult, error) {
	return LoadTaskResult{Status: LoadTaskBlocked, Message: "script Worker Package is not provided by the active composition"}, nil
}

func (s *Supervisor) scriptTaskAdapter() LoadTaskAdapter {
	if s == nil {
		return unavailableScriptTaskAdapter{}
	}
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	return s.scriptTaskAdapterLocked()
}

// scriptTaskAdapterForPackage resolves a declarative service runner's exact
// Script Worker Package. A service can therefore select a shared script
// implementation without making the builder installer know a concrete
// executable or provider name. An omitted implementation uses the active
// composition default for older in-memory plans.
func (s *Supervisor) scriptTaskAdapterForPackage(packageID string) LoadTaskAdapter {
	packageID = strings.TrimSpace(packageID)
	if packageID == "" {
		return s.scriptTaskAdapter()
	}
	if s == nil {
		return unavailableScriptTaskAdapter{}
	}
	plugin, found := s.resolveExecutionPlugin(packageID, "", "", PackageRoleWorker)
	if !found || plugin == nil {
		return unavailableScriptTaskAdapter{}
	}
	invoker, ok := plugin.(PluginInvoker)
	if !ok {
		return unavailableScriptTaskAdapter{}
	}
	return newScriptTaskPackageAdapter(invoker, packageID, s.publishWorkerEvents)
}

// scriptTaskAdapterLocked is used by reconciliation paths that already hold
// Supervisor.reconcileMu.
func (s *Supervisor) scriptTaskAdapterLocked() LoadTaskAdapter {
	if s.scriptPackage != nil {
		return newScriptTaskPackageAdapter(s.scriptPackage, s.scriptPackage.ID(), s.publishWorkerEvents)
	}
	if !s.allowScriptFallback {
		return unavailableScriptTaskAdapter{}
	}
	return ScriptLoadTaskAdapter{Platform: currentHostPlatform()}
}
