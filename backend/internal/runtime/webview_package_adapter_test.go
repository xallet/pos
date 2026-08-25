package runtime

import (
	"context"
	"encoding/json"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	webviewprotocol "github.com/akive/xallet/backend/protocol/webview"
)

type recordingWebviewPackage struct {
	invocations []PluginInvocation
}

func (p *recordingWebviewPackage) ID() string { return webviewOrganizerPackageID }

func (p *recordingWebviewPackage) Descriptor() pluginprotocol.Descriptor {
	return pluginprotocol.Descriptor{
		ID: p.ID(), Version: "0.1.0", Protocol: pluginprotocol.Version,
		Kinds:        []pluginprotocol.Kind{pluginprotocol.KindOrganizer},
		Capabilities: []string{pluginprotocol.CapabilityApply, pluginprotocol.CapabilityObserve, pluginprotocol.CapabilityRemove, pluginprotocol.CapabilityHealth},
		Surfaces:     []pluginprotocol.Surface{pluginprotocol.SurfaceAction, pluginprotocol.SurfaceObservation},
	}
}

func (p *recordingWebviewPackage) Apply(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingWebviewPackage) Remove(context.Context, Manifest, *Driver) (pluginprotocol.Result, error) {
	return pluginprotocol.Result{}, nil
}

func (p *recordingWebviewPackage) Invoke(_ context.Context, invocation PluginInvocation) (pluginprotocol.Result, error) {
	p.invocations = append(p.invocations, invocation)
	var input webviewprotocol.Request
	if err := json.Unmarshal(invocation.Intent, &input); err != nil {
		return pluginprotocol.Result{}, err
	}
	response := webviewprotocol.Response{Protocol: webviewprotocol.Version, RequestID: input.RequestID, OK: true, SessionID: input.SessionID, Status: "ready"}
	response.Capabilities = []webviewprotocol.Capability{{Name: "click", Effect: webviewprotocol.EffectExternal}}
	switch input.Operation {
	case webviewprotocol.OperationObserve:
		response.Observation = &webviewprotocol.Observation{State: json.RawMessage(`{"ready":true}`)}
	case webviewprotocol.OperationAct:
		response.Action = &webviewprotocol.ActionResult{Output: json.RawMessage(`{"ok":true}`)}
	case webviewprotocol.OperationEvents:
		response.Events = &webviewprotocol.EventBatch{Cursor: "cursor-1"}
	case webviewprotocol.OperationClose:
		response.Status = "stopped"
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return pluginprotocol.Result{}, err
	}
	return pluginprotocol.Result{Status: response.Status, Payload: payload}, nil
}

func TestSupervisorRoutesWebviewSessionsThroughSelectedPackage(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	packagePlugin := &recordingWebviewPackage{}
	supervisor.webviewPackage = packagePlugin
	supervisor.SetWebviewPackageFallback(false)

	controller, err := supervisor.AttachWebviewController(context.Background(), DisplayInteractionTarget{
		Kind:      "browser",
		Endpoints: []DisplayInteractionTargetEndpoint{{Name: "cdp", Protocol: "cdp", URL: "http://127.0.0.1:9222"}},
	}, "cdp", nil)
	if err != nil {
		t.Fatalf("attach through selected Webview Package: %v", err)
	}
	if _, err := controller.Observe(context.Background(), webviewprotocol.ObserveRequest{}); err != nil {
		t.Fatalf("observe through selected Webview Package: %v", err)
	}
	if _, err := controller.Act(context.Background(), webviewprotocol.ActionRequest{Name: "click"}); err != nil {
		t.Fatalf("act through selected Webview Package: %v", err)
	}
	if err := controller.Close(context.Background()); err != nil {
		t.Fatalf("close through selected Webview Package: %v", err)
	}
	if len(packagePlugin.invocations) != 4 || packagePlugin.invocations[0].Operation != pluginprotocol.OperationApply || packagePlugin.invocations[1].Operation != pluginprotocol.OperationObserve || packagePlugin.invocations[2].Operation != pluginprotocol.OperationApply || packagePlugin.invocations[3].Operation != pluginprotocol.OperationRemove {
		t.Fatalf("unexpected Webview Package invocation sequence: %+v", packagePlugin.invocations)
	}
}

func TestExplicitCompositionDisablesDirectWebviewFallback(t *testing.T) {
	store := NewStore(HostDesktop, NewCatalog(nil))
	supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, &fakeRunner{})
	supervisor.SetWebviewPackageFallback(false)
	_, err := supervisor.AttachWebviewController(context.Background(), DisplayInteractionTarget{
		Kind:      "browser",
		Endpoints: []DisplayInteractionTargetEndpoint{{Name: "cdp", Protocol: "cdp", URL: "http://127.0.0.1:9222"}},
	}, "cdp", nil)
	if err == nil {
		t.Fatal("expected explicit composition without Webview Package to fail")
	}
}
