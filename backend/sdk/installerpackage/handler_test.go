package installerpackage

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type testCommandRunner struct {
	calls []string
}

func (r *testCommandRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, binary+" "+strings.Join(args, " "))
	return []byte("private native output"), nil
}

func TestScopedHandlerOwnsTypedInstallerAction(t *testing.T) {
	runner := &testCommandRunner{}
	handler := NewHandler(Config{
		PluginID: "xallet.io/npm-manager", Manager: "npm", Runner: runner,
		LookPath: func(string) (string, error) { return "/private/npm", nil },
	})
	input := installerprotocol.NewRequest("install-1", installerprotocol.OperationInstall)
	input.Manager, input.Package = "npm", "typescript"
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-1", Operation: pluginprotocol.OperationApply,
		Plugin: "xallet.io/npm-manager", Kind: pluginprotocol.KindManager, Intent: payload,
	})
	if !response.OK || response.Result == nil || len(response.Result.Payload) == 0 {
		t.Fatalf("unexpected installer Manager response: %+v", response)
	}
	if len(runner.calls) != 1 || runner.calls[0] != "npm install --global typescript" {
		t.Fatalf("unexpected installer command: %v", runner.calls)
	}
	if response.Result.Output != "" || strings.Contains(string(response.Result.Payload), "private native output") {
		t.Fatalf("native installer output crossed SDK boundary: %+v", response.Result)
	}
}

func TestScopedHandlerRejectsForeignManager(t *testing.T) {
	handler := NewHandler(Config{PluginID: "xallet.io/npm-manager", Manager: "npm", LookPath: func(string) (string, error) { return "", errors.New("not found") }})
	input := installerprotocol.NewRequest("install-foreign", installerprotocol.OperationInstall)
	input.Manager, input.Package = "homebrew", "jq"
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin-foreign", Operation: pluginprotocol.OperationApply,
		Plugin: "xallet.io/npm-manager", Kind: pluginprotocol.KindManager, Intent: payload,
	})
	if response.OK {
		t.Fatalf("scoped npm handler accepted a foreign manager: %+v", response)
	}
}
