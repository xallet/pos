package adaptercomponent

import (
	"context"
	"strings"
	"testing"

	"github.com/akive/xallet/backend/internal/pluginprotocol"
)

type recordingRunner struct {
	binary string
	args   []string
}

func (r *recordingRunner) Run(_ context.Context, _ string, binary string, args []string) ([]byte, error) {
	r.binary = binary
	r.args = append([]string(nil), args...)
	return []byte("provider output"), nil
}

func TestHandlerUsesProviderDefaults(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{
		PluginID:     "cloudflare",
		Provider:     "cloudflare",
		DeployBinary: "npx",
		DeployArgs:   []string{"wrangler", "deploy"},
		RemoveBinary: func(string) string { return "npx" },
		RemoveArgs:   func(project string) []string { return []string{"wrangler", "delete", "--name", project, "--force"} },
		Runner:       runner,
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "one", Operation: pluginprotocol.OperationRemove,
		Plugin: "cloudflare", Provider: "cloudflare", Project: "demo-worker",
	})
	if !response.OK || runner.binary != "npx" || strings.Join(runner.args, " ") != "wrangler delete --name demo-worker --force" {
		t.Fatalf("unexpected adapter response or command: %+v %s %v", response, runner.binary, runner.args)
	}
}

func TestHandlerHonorsConfiguredCommand(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{PluginID: "vercel", Provider: "vercel", Runner: runner})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "two", Operation: pluginprotocol.OperationApply,
		Plugin: "vercel", Provider: "vercel", Command: "npm run deploy:vercel", Args: []string{"--debug"},
	})
	if !response.OK || runner.binary != "npm" || strings.Join(runner.args, " ") != "run deploy:vercel --debug" {
		t.Fatalf("unexpected adapter response or command: %+v %s %v", response, runner.binary, runner.args)
	}
}
