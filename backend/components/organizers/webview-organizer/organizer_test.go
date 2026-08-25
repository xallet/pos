package webvieworganizer

import (
	"context"
	"encoding/json"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	webviewprotocol "github.com/akive/xallet/backend/protocol/webview"
)

type fakeController struct {
	closed bool
}

func (c *fakeController) Close(context.Context) error {
	c.closed = true
	return nil
}

func (*fakeController) Capabilities(context.Context) ([]webviewprotocol.Capability, error) {
	return []webviewprotocol.Capability{{Name: "observe", Effect: webviewprotocol.EffectRead}}, nil
}

func (*fakeController) Observe(context.Context, webviewprotocol.ObserveRequest) (webviewprotocol.Observation, error) {
	return webviewprotocol.Observation{State: json.RawMessage(`{"ready":true}`)}, nil
}

func (*fakeController) Act(_ context.Context, request webviewprotocol.ActionRequest) (webviewprotocol.ActionResult, error) {
	return webviewprotocol.ActionResult{Output: json.RawMessage(`{"action":"` + request.Name + `"}`)}, nil
}

func (*fakeController) Events(context.Context, webviewprotocol.EventRequest) (webviewprotocol.EventBatch, error) {
	return webviewprotocol.EventBatch{Cursor: "cursor-1"}, nil
}

func packageRequest(t *testing.T, operation string, input webviewprotocol.Request) pluginprotocol.Request {
	t.Helper()
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin:" + operation,
		Operation: operation, Surface: pluginprotocol.SurfaceForOperation(operation),
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
		WorkerID: input.SessionID, LoadID: input.SessionID, Intent: payload,
	}
}

func TestHandlerKeepsWebviewSessionsInsideOrganizerPackage(t *testing.T) {
	controller := &fakeController{}
	handler := NewHandler(Config{Attach: func(context.Context, webviewprotocol.Request) (webviewprotocol.Controller, error) {
		return controller, nil
	}})

	attach := webviewprotocol.NewRequest("webview:attach", webviewprotocol.OperationAttach)
	attach.SessionID = "session-1"
	attach.Adapter = "cdp"
	response := handler.Handle(packageRequest(t, pluginprotocol.OperationApply, attach))
	if !response.OK || response.Result == nil || response.Result.Status != "ready" {
		t.Fatalf("unexpected attach response: %+v", response)
	}

	act := webviewprotocol.NewRequest("webview:act", webviewprotocol.OperationAct)
	act.SessionID = "session-1"
	act.Action = &webviewprotocol.ActionRequest{Name: "click"}
	response = handler.Handle(packageRequest(t, pluginprotocol.OperationApply, act))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected action response: %+v", response)
	}
	var actionResponse webviewprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &actionResponse); err != nil {
		t.Fatalf("decode action response: %v", err)
	}
	if actionResponse.Action == nil || actionResponse.Action.Output == nil {
		t.Fatalf("expected typed action result, got %+v", actionResponse)
	}

	observe := webviewprotocol.NewRequest("webview:observe", webviewprotocol.OperationObserve)
	observe.SessionID = "session-1"
	response = handler.Handle(packageRequest(t, pluginprotocol.OperationObserve, observe))
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected observe response: %+v", response)
	}

	closeRequest := webviewprotocol.NewRequest("webview:close", webviewprotocol.OperationClose)
	closeRequest.SessionID = "session-1"
	response = handler.Handle(packageRequest(t, pluginprotocol.OperationRemove, closeRequest))
	if !response.OK || response.Result == nil || response.Result.Status != "stopped" || !controller.closed {
		t.Fatalf("unexpected close response: %+v closed=%v", response, controller.closed)
	}
}

func TestHandlerRejectsMissingWebviewIntent(t *testing.T) {
	handler := NewHandler(Config{})
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "missing-intent", Operation: pluginprotocol.OperationApply,
		Surface: pluginprotocol.SurfaceAction, Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	}
	response := handler.Handle(request)
	if response.OK || response.Error == "" {
		t.Fatalf("expected missing intent failure, got %+v", response)
	}
}

func TestAttachControllerValidatesPublicDevelopmentBoundary(t *testing.T) {
	if _, err := AttachController(context.Background(), webviewprotocol.Request{}); err == nil {
		t.Fatal("expected invalid attach request to fail")
	}
}
