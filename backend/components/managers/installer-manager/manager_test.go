package installermanager

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	installerprotocol "github.com/akive/xallet/backend/protocol/installer"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingRunner struct {
	calls []string
}

func (r *recordingRunner) Run(_ context.Context, binary string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, binary+" "+strings.Join(args, " "))
	if binary == "brew" && len(args) > 0 && args[0] == "list" {
		return []byte("jq 1.7.1\nnode 22.0.0\n"), nil
	}
	return []byte("native output that must stay private"), nil
}

func TestHandlerInstallsThroughTypedIntent(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{
		Runner: runner,
		LookPath: func(binary string) (string, error) {
			if binary == "brew" || binary == "python3" {
				return "/private/" + binary, nil
			}
			return "", errors.New("not found")
		},
	})

	input := installerprotocol.NewRequest("install-1", installerprotocol.OperationInstall)
	input.Manager, input.Package, input.Binary = "homebrew", "python@3.12", "python3"
	response := invokeRequest(handler, pluginprotocol.OperationApply, input)
	if !response.OK || response.Result == nil || len(response.Result.Payload) == 0 {
		t.Fatalf("unexpected install response: %+v", response)
	}
	if len(runner.calls) != 1 || runner.calls[0] != "brew install python@3.12" {
		t.Fatalf("unexpected installer command: %v", runner.calls)
	}
	if response.Result.Output != "" || strings.Contains(response.Result.Message, "native output") {
		t.Fatalf("native installer output crossed the Package boundary: %+v", response.Result)
	}
}

func TestHandlerVerifiesAndListsWithoutRawOutput(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{
		Runner: runner,
		LookPath: func(binary string) (string, error) {
			if binary == "brew" || binary == "python3" {
				return "/private/" + binary, nil
			}
			return "", errors.New("not found")
		},
	})

	verify := installerprotocol.NewRequest("verify-1", installerprotocol.OperationVerify)
	verify.Binary = "python3"
	response := invokeRequest(handler, pluginprotocol.OperationObserve, verify)
	var verified installerprotocol.Response
	if !response.OK || json.Unmarshal(response.Result.Payload, &verified) != nil || !verified.Installed {
		t.Fatalf("unexpected verify response: %+v", response)
	}

	list := installerprotocol.NewRequest("list-1", installerprotocol.OperationList)
	list.Manager = "homebrew"
	response = invokeRequest(handler, pluginprotocol.OperationObserve, list)
	var listed installerprotocol.Response
	if !response.OK || json.Unmarshal(response.Result.Payload, &listed) != nil || len(listed.Installations) != 2 {
		t.Fatalf("unexpected list response: %+v", response)
	}
	if strings.Contains(string(response.Result.Payload), "/private/") || response.Result.Output != "" {
		t.Fatalf("private installer data crossed response boundary: %+v", response.Result)
	}
}

func TestHandlerReturnsBuilderCatalogThroughTypedBoundary(t *testing.T) {
	handler := NewHandler(Config{})
	request := installerprotocol.NewRequest("catalog-1", installerprotocol.OperationCatalog)
	request.Capability = "runtime.python"
	response := invokeRequest(handler, pluginprotocol.OperationObserve, request)
	var catalog installerprotocol.Response
	if !response.OK || response.Result == nil || json.Unmarshal(response.Result.Payload, &catalog) != nil {
		t.Fatalf("unexpected catalog response: %+v", response)
	}
	if len(catalog.Recipes) == 0 || catalog.Recipes[0].Capability != "runtime.python" || catalog.Recipes[0].Package == "" {
		t.Fatalf("unexpected Builder catalog: %+v", catalog)
	}
	if strings.Contains(string(response.Result.Payload), "private") || response.Result.Output != "" {
		t.Fatalf("private installer data crossed catalog boundary: %+v", response.Result)
	}
}

func TestHandlerDescriptorAndOperationSurface(t *testing.T) {
	handler := NewHandler(Config{})
	handshake := handler.Handle(pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "handshake-1", Operation: pluginprotocol.OperationHandshake})
	if !handshake.OK || handshake.Plugin == nil || handshake.Plugin.ID != DefaultPluginID {
		t.Fatalf("unexpected handshake: %+v", handshake)
	}
	if !contains(handshake.Plugin.Provides, "package.install.action") || !contains(handshake.Plugin.Provides, "package.builder.catalog") {
		t.Fatalf("installer action capability missing: %+v", handshake.Plugin.Provides)
	}
}

func TestScopedHandlerRejectsOtherManager(t *testing.T) {
	handler := NewHandler(Config{PluginID: "xallet.io/npm-manager", Manager: "npm"})
	input := installerprotocol.NewRequest("install-foreign", installerprotocol.OperationInstall)
	input.Manager, input.Package = "homebrew", "jq"
	response := invokeRequest(handler, pluginprotocol.OperationApply, input, "xallet.io/npm-manager")
	if response.OK {
		t.Fatalf("scoped npm Manager accepted a homebrew request: %+v", response)
	}
}

func TestManifestConfigValidatesManagerScope(t *testing.T) {
	if err := (ManifestConfig{Manager: "npm"}).Validate(); err != nil {
		t.Fatal(err)
	}
	if err := (ManifestConfig{}).Validate(); err == nil {
		t.Fatal("expected an installer Manager config without a manager to fail")
	}
}

func invokeRequest(handler Handler, operation string, input installerprotocol.Request, pluginID ...string) pluginprotocol.Response {
	payload, _ := json.Marshal(input)
	plugin := DefaultPluginID
	if len(pluginID) > 0 && strings.TrimSpace(pluginID[0]) != "" {
		plugin = pluginID[0]
	}
	return handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: input.RequestID + ":plugin", Operation: operation,
		Plugin: plugin, Kind: pluginprotocol.KindManager, Intent: payload,
	})
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
