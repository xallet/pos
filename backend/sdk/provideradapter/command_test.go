package provideradapter

import (
	"context"
	"strings"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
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

type contextRecordingRunner struct {
	value       any
	deadline    time.Time
	hasDeadline bool
}

func (r *contextRecordingRunner) Run(ctx context.Context, _ string, _ string, _ []string) ([]byte, error) {
	r.value = ctx.Value(contextKey("provider"))
	r.deadline, r.hasDeadline = ctx.Deadline()
	return nil, nil
}

type contextKey string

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

func TestHandlerUsesOrganizerPlanCommand(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{
		PluginID: "terraform", Provider: "terraform",
		PlanBinary: "terraform", PlanArgs: []string{"plan", "-input=false"}, Runner: runner,
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "three", Operation: pluginprotocol.OperationPlan,
		Plugin: "terraform", Provider: "terraform",
	})
	if !response.OK || runner.binary != "terraform" || strings.Join(runner.args, " ") != "plan -input=false" {
		t.Fatalf("unexpected organizer plan response or command: %+v %s %v", response, runner.binary, runner.args)
	}
}

func TestHandlerAllowsDirectoryOrganizerRemovalWithoutProject(t *testing.T) {
	runner := &recordingRunner{}
	handler := NewHandler(Config{
		PluginID: "kubernetes", Provider: "kubernetes",
		RemoveBinary: func(string) string { return "kubectl" },
		RemoveArgs:   func(string) []string { return []string{"delete", "-f", "."} },
		Runner:       runner,
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "four", Operation: pluginprotocol.OperationRemove,
		Plugin: "kubernetes", Provider: "kubernetes",
	})
	if !response.OK || runner.binary != "kubectl" || strings.Join(runner.args, " ") != "delete -f ." {
		t.Fatalf("unexpected organizer removal response or command: %+v %s %v", response, runner.binary, runner.args)
	}
}

func TestHandlerPassesTransportContextAndRequestDeadlineToProviderCommand(t *testing.T) {
	runner := &contextRecordingRunner{}
	handler := NewHandler(Config{
		PluginID: "terraform", Provider: "terraform", DeployBinary: "terraform", Runner: runner,
	})
	deadline := time.Now().Add(time.Minute)
	response := handler.HandleContext(context.WithValue(context.Background(), contextKey("provider"), "transport"), pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "context", Operation: pluginprotocol.OperationApply,
		Plugin: "terraform", Provider: "terraform", Deadline: deadline,
	})
	if !response.OK || runner.value != "transport" || !runner.hasDeadline || !runner.deadline.Equal(deadline) {
		t.Fatalf("provider command did not receive transport context: %+v value=%v deadline=%v", response, runner.value, runner.deadline)
	}
}
