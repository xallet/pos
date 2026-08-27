package shellprobeorganizer

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	shellprotocol "github.com/akive/xallet/backend/protocol/shell"
)

type recordingRunner struct {
	directory string
	command   string
	args      []string
	err       error
}

func (r *recordingRunner) Run(_ context.Context, directory string, _ map[string]string, command string, args ...string) error {
	r.directory, r.command, r.args = directory, command, append([]string(nil), args...)
	return r.err
}

func TestHandlerReturnsTypedShellProbeWithoutCommandOutput(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{Runner: runner})
	request := shellprotocol.NewRequest("shell-1", t.TempDir(), "health-check", "--ready")
	intent, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-shell-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if !response.OK || response.Result == nil || response.Result.Output != "" {
		t.Fatalf("unexpected shell response: %+v", response)
	}
	var value shellprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if !value.OK || !value.Healthy || value.RequestID != request.RequestID {
		t.Fatalf("unexpected typed shell response: %+v", value)
	}
	if runner.directory != request.WorkingDir || runner.command != "health-check" || strings.Join(runner.args, " ") != "--ready" {
		t.Fatalf("unexpected runner call: dir=%q command=%q args=%v", runner.directory, runner.command, runner.args)
	}
}

func TestHandlerSanitizesShellFailure(t *testing.T) {
	runner := &recordingRunner{err: errors.New("private token and raw output")}
	handler := NewHandler(Config{Runner: runner})
	request := shellprotocol.NewRequest("shell-fail", ".", "health-check")
	intent, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-shell-fail", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected shell failure response: %+v", response)
	}
	var value shellprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Healthy || value.Message != "shell command probe failed" || strings.Contains(value.Message, "private") {
		t.Fatalf("shell failure was not sanitized: %+v", value)
	}
}

func TestHandlerEnforcesDeclarativeArgumentLimit(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{Runner: runner, MaxArgs: 1})
	request := shellprotocol.NewRequest("shell-limit", ".", "health-check", "one", "two")
	intent, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-shell-limit", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer, Intent: intent,
	})
	if response.OK {
		t.Fatalf("expected shell argument limit response: %+v", response)
	}
	if runner.command != "" {
		t.Fatalf("runner should not be called when the limit is exceeded: %+v", runner)
	}
}

func TestManifestConfigValidation(t *testing.T) {
	if err := (ManifestConfig{MaxArgs: 64}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, config := range []ManifestConfig{{MaxArgs: -1}, {MaxArgs: 257}} {
		if err := config.Validate(); err == nil {
			t.Fatalf("expected invalid shell config %+v", config)
		}
	}
}
