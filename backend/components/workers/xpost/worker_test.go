package xpost

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	webviewprotocol "github.com/akive/xallet/backend/protocol/webview"
)

type fakeController struct {
	observations int
	actions      []webviewprotocol.ActionRequest
}

func (f *fakeController) Close(context.Context) error { return nil }

func (f *fakeController) Capabilities(context.Context) ([]webviewprotocol.Capability, error) {
	return nil, nil
}

func (f *fakeController) Observe(context.Context, webviewprotocol.ObserveRequest) (webviewprotocol.Observation, error) {
	f.observations++
	return webviewprotocol.Observation{}, nil
}

func (f *fakeController) Act(_ context.Context, action webviewprotocol.ActionRequest) (webviewprotocol.ActionResult, error) {
	f.actions = append(f.actions, action)
	var input struct {
		Selector string `json:"selector"`
	}
	if err := json.Unmarshal(action.Input, &input); err != nil {
		return webviewprotocol.ActionResult{}, err
	}
	if strings.Contains(input.Selector, "tweetTextarea_0") || strings.Contains(input.Selector, "tweetButton\"") {
		return webviewprotocol.ActionResult{}, nil
	}
	return webviewprotocol.ActionResult{}, context.Canceled
}

func TestRunUsesWebviewActions(t *testing.T) {
	controller := &fakeController{}
	result, err := Run(context.Background(), controller, Request{Text: "hello", Publish: true})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Published || result.CompletedAt.IsZero() {
		t.Fatalf("unexpected result: %+v", result)
	}
	if controller.observations == 0 || len(controller.actions) != 2 {
		t.Fatalf("expected observe, fill, and click calls; observations=%d actions=%+v", controller.observations, controller.actions)
	}
	if controller.actions[0].Name != "fill" || controller.actions[1].Name != "click" {
		t.Fatalf("unexpected action sequence: %+v", controller.actions)
	}
}

func TestRunRequiresText(t *testing.T) {
	_, err := Run(context.Background(), &fakeController{}, Request{})
	if err == nil || !strings.Contains(err.Error(), "text is required") {
		t.Fatalf("expected text validation error, got %v", err)
	}
}
