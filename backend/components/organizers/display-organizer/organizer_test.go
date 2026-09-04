package displayorganizer

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	displayprotocol "github.com/akive/xallet/backend/protocol/display"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	"github.com/akive/xallet/backend/sdk/hostpermit"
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
	open := handler.Handle(displayPluginRequest(t, "plugin-open", displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "open-1", Operation: displayprotocol.OperationSurfaceOpen,
		SurfaceID: "surface", Placement: "host-native",
	}, openPayload))
	if !open.OK {
		t.Fatalf("open failed: %+v", open)
	}
	capturePayload := actionPayload(t, displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "capture-1", Operation: displayprotocol.OperationSurfaceCapture,
		SurfaceID: "surface",
	})
	capture := handler.Handle(displayPluginRequest(t, "plugin-capture", displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "capture-1", Operation: displayprotocol.OperationSurfaceCapture,
		SurfaceID: "surface",
	}, capturePayload))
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
	action := displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "permission-1",
		Operation: displayprotocol.OperationPermissionOpen, Permission: "windows.screen-capture",
	}
	result := handler.Handle(displayPluginRequest(t, "plugin-permission", action, payload))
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

func TestHandlerRejectsDisplayCaptureWithoutHostPermit(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{OS: "windows", Runner: runner})
	openAction := displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "open-unpermitted", Operation: displayprotocol.OperationSurfaceOpen,
		SurfaceID: "surface-unpermitted", Placement: "host-native",
	}
	if result := handler.Handle(displayPluginRequest(t, "plugin-open-unpermitted", openAction, actionPayload(t, openAction))); !result.OK {
		t.Fatalf("open display surface: %+v", result)
	}
	capture := displayprotocol.Request{
		Protocol: displayprotocol.Version, RequestID: "capture-unpermitted", Operation: displayprotocol.OperationSurfaceCapture,
		SurfaceID: "surface-unpermitted",
	}
	result := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-capture-unpermitted", Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, NodeID: "node:main", Kind: pluginprotocol.KindOrganizer,
		Intent: actionPayload(t, capture),
	})
	if result.OK || len(runner.calls) != 0 {
		t.Fatalf("display capture crossed a missing Host permit: result=%+v calls=%v", result, runner.calls)
	}
}

func displayPluginRequest(t *testing.T, requestID string, action displayprotocol.Request, intent []byte) pluginprotocol.Request {
	t.Helper()
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: requestID, Operation: pluginprotocol.OperationApply,
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, NodeID: "node:main",
		Kind: pluginprotocol.KindOrganizer, ItemID: action.SurfaceID, LoadID: action.RequestID, Intent: intent,
	}
	capabilities := displayHostCapabilities(action)
	if len(capabilities) == 0 {
		return request
	}
	context := make([]string, len(capabilities))
	for index, capability := range capabilities {
		context[index] = string(capability)
	}
	request.Authorization = &packageprotocol.AuthorizationContext{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: action.RequestID, Decision: packageprotocol.AuthorizationApproved,
		Action: pluginprotocol.OperationApply, Capability: "organizer.apply", PackageID: DefaultPluginID, NodeID: "node:main",
		ItemID: action.SurfaceID, CapabilityContext: context,
	}
	now := time.Now().UTC()
	for _, capability := range capabilities {
		wanted, err := hostpermit.Request(request, capability, func(value *hostprotocol.EnforcementRequest) {
			bindDisplayHostIntent(value, action, capability)
		})
		if err != nil {
			t.Fatal(err)
		}
		permit, err := hostprotocol.NewCapabilityPermit(wanted, now, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		request.HostDecisions = append(request.HostDecisions, hostprotocol.EnforcementDecision{
			Protocol: hostprotocol.Version, RequestID: wanted.RequestID, Capability: capability,
			Allowed: true, Code: "host.display.allowed", Reason: "allowed", EnforcedAt: now, Permit: &permit,
		})
	}
	return request
}

func actionPayload(t *testing.T, value displayprotocol.Request) []byte {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}
