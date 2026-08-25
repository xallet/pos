package runtime

import (
	"context"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingScriptPlugin struct {
	invocation PluginInvocation
}

func (p *recordingScriptPlugin) ID() string { return scriptRunnerPackageID }

func (p *recordingScriptPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version}
}

func (p *recordingScriptPlugin) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingScriptPlugin) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingScriptPlugin) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocation = invocation
	return pluginprotocol.Result{Status: "completed", Message: "script Worker completed"}, nil
}

func TestScriptTaskPackageAdapterInvokesWorkerPackage(t *testing.T) {
	plugin := &recordingScriptPlugin{}
	adapter := newScriptTaskPackageAdapter(plugin, plugin.ID())
	result, err := adapter.Execute(context.Background(), LoadTask{
		ID: "prepare", Action: LoadTaskShellScript, Approval: "approved",
		Run: map[string]LoadScriptVariant{"default": {Shell: LoadShellSH, Script: "echo ready"}},
	})
	if err != nil || result.Status != LoadTaskReady {
		t.Fatalf("unexpected script Package result: %+v, %v", result, err)
	}
	if plugin.invocation.Operation != pluginprotocol.OperationApply || plugin.invocation.Kind != pluginprotocol.KindWorker {
		t.Fatalf("unexpected script Worker invocation: %+v", plugin.invocation)
	}
	if plugin.invocation.Driver == nil || plugin.invocation.Driver.Command != "sh" || len(plugin.invocation.Driver.Args) != 3 || plugin.invocation.Driver.Args[2] != "echo ready" {
		t.Fatalf("unexpected script command: %+v", plugin.invocation.Driver)
	}
	if plugin.invocation.ApprovalID != "approved" {
		t.Fatalf("expected enclosing approval to cross as approval identity, got %q", plugin.invocation.ApprovalID)
	}
}
