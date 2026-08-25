package runtime

import (
	"context"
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
