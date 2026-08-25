package displayorganizer

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	displayprotocol "github.com/akive/xallet/backend/protocol/display"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingRunner struct{ calls []string }

func (r *recordingRunner) Run(_ context.Context, command string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, command)
	return []byte("png"), nil
}

func (r *recordingRunner) Start(string, ...string) (RunningCommand, error) {
	return fakeProcess{}, nil
}

type fakeProcess struct{}

func (fakeProcess) Signal(os.Signal) error { return nil }
func (fakeProcess) Kill() error            { return nil }
func (fakeProcess) Wait() error            { return nil }

func TestHandlerKeepsInteractiveSurfaceStateInsideOrganizer(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{OS: "windows", Runner: runner})
	openPayload := actionPayload(t, displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "open-1", Operation: displayprotocol.OperationSurfaceOpen,
		SurfaceID: "surface", Placement: "host-native",
	})
	open := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-open", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: openPayload,
	})
	if !open.OK {
		t.Fatalf("open failed: %+v", open)
	}
	capturePayload := actionPayload(t, displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "capture-1", Operation: displayprotocol.OperationSurfaceCapture,
		SurfaceID: "surface",
	})
	capture := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-capture", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: capturePayload,
	})
	if !capture.OK || capture.Result == nil {
		t.Fatalf("capture failed: %+v", capture)
	}
	var value displayprotocol.Response
	if err := json.Unmarshal(capture.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if string(value.Capture) != "png" || len(runner.calls) != 1 {
		t.Fatalf("unexpected capture response: %+v calls=%v", value, runner.calls)
	}
}

func TestHandlerOpensPermissionOnboardingThroughOrganizer(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{OS: "windows", Runner: runner})
	payload := actionPayload(t, displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "permission-1",
		Operation: displayprotocol.OperationPermissionOpen, Permission: "windows.screen-capture",
	})
	result := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-permission", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
	if !result.OK || result.Result == nil {
		t.Fatalf("permission onboarding failed: %+v", result)
	}
	var value displayprotocol.Response
	if err := json.Unmarshal(result.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if !value.PermissionOpened || value.Permission != "windows.screen-capture" || len(runner.calls) != 1 || runner.calls[0] != "cmd" {
		t.Fatalf("unexpected permission response: %+v calls=%v", value, runner.calls)
	}
}

func actionPayload(t *testing.T, value displayprotocol.Request) []byte {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}
