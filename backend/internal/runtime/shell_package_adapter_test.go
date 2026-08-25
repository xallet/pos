package runtime

import (
	"context"
	"encoding/json"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	shellprotocol "github.com/akive/xallet/backend/protocol/shell"
)

type recordingShellPlugin struct {
	invocation PluginInvocation
}

func (p *recordingShellPlugin) ID() string { return shellOrganizerPackageID }

func (p *recordingShellPlugin) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version}
}

func (p *recordingShellPlugin) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingShellPlugin) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingShellPlugin) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocation = invocation
	var request shellprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &request); err != nil {
		return pluginprotocol.Result{}, err
	}
	payload, err := json.Marshal(shellprotocol.Response{
		Protocol: shellprotocol.Version, RequestID: request.RequestID, OK: true, Healthy: true,
		Message: "command health probe passed",
	})
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Payload: payload}, nil
}

func TestPackageShellProbeKeepsEnvironmentHostOnly(t *testing.T) {
	plugin := &recordingShellPlugin{}
	adapter := newPackageShellProbe(plugin, shellOrganizerPackageID)
	result := adapter.ProbeCommand(context.Background(), t.TempDir(), Manifest{ID: "worker:one"}, &Driver{
		CWD: "project", Environment: map[string]string{"HEALTH_TOKEN": "private"},
	}, "health-check", []string{"--ready"})
	if !result.Configured || !result.Healthy {
		t.Fatalf("unexpected package shell result: %+v", result)
	}
	if plugin.invocation.SecretEnvironment["HEALTH_TOKEN"] != "private" {
		t.Fatalf("expected environment to stay host-only: %+v", plugin.invocation.SecretEnvironment)
	}
	var request shellprotocol.Request
	if err := json.Unmarshal(plugin.invocation.Intent, &request); err != nil {
		t.Fatal(err)
	}
	if request.Command != "health-check" || len(request.Args) != 1 || request.Args[0] != "--ready" || request.WorkingDir == "" {
		t.Fatalf("unexpected shell request: %+v", request)
	}
}

type fakeShellProbe struct {
	result HealthProbeResult
}

func (f fakeShellProbe) ProbeCommand(context.Context, string, Manifest, *Driver, string, []string) HealthProbeResult {
	return f.result
}

func TestDefaultHealthProberUsesShellPackageAndCanDenyFallback(t *testing.T) {
	runner := &healthRunner{}
	prober := NewDefaultHealthProber(runner)
	prober.SetShellProbeAdapter(fakeShellProbe{result: HealthProbeResult{Configured: true, Healthy: true, Message: "from shell Package"}})
	result := prober.Probe(context.Background(), t.TempDir(), Manifest{ID: "worker:one", Health: &HealthCheck{Command: "health-check --ready"}}, nil)
	if !result.Healthy || result.Message != "from shell Package" || len(runner.calls) != 0 {
		t.Fatalf("expected shell Package probe, got result=%+v calls=%v", result, runner.calls)
	}

	prober.SetShellProbeAdapter(nil)
	prober.SetShellFallback(false)
	result = prober.Probe(context.Background(), t.TempDir(), Manifest{ID: "worker:one", Health: &HealthCheck{Command: "health-check"}}, nil)
	if result.Healthy || result.Message != "shell health probing is not provided by the active composition" {
		t.Fatalf("expected explicit composition to deny shell fallback, got %+v", result)
	}
}
