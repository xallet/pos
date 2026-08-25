package scriptrunner

import (
	"context"
	"errors"
	"testing"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type recordingRunner struct {
	directory string
	command   string
	args      []string
	output    []byte
	err       error
}

func (r *recordingRunner) Run(_ context.Context, directory, command string, args []string) ([]byte, error) {
	r.directory, r.command, r.args = directory, command, append([]string(nil), args...)
	return r.output, r.err
}

func TestHandlerRunsApprovedWorkerAndReturnsNormalizedObservation(t *testing.T) {
	runner := &recordingRunner{output: []byte("script result\n")}
	handler := NewHandler(Config{Runner: runner})
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "worker-1", Plugin: DefaultPluginID,
		Kind: pluginprotocol.KindWorker, Operation: pluginprotocol.OperationApply,
		PackageID: "package:worker/local-script", WorkerID: "worker:script/one", BuilderPackageID: "package:builder/node", ApprovalID: "approval-1",
		WorkDir: "/private/project", Command: "node", Args: []string{"index.js"},
	}
	response := handler.Handle(request)
	if !response.OK || response.Result == nil || response.Result.Status != "completed" {
		t.Fatalf("unexpected response: %+v", response)
	}
	if response.Result.Output != "script result" {
		t.Fatalf("unexpected action output: %q", response.Result.Output)
	}
	if runner.directory != "/private/project" || runner.command != "node" || len(runner.args) != 1 || runner.args[0] != "index.js" {
		t.Fatalf("runner did not receive command: %+v", runner)
	}
	if response.Result.Observation == nil || len(response.Result.Observation.Workers) != 1 || response.Result.Observation.Workers[0].ID != "worker:script/one" {
		t.Fatalf("missing Worker observation: %+v", response.Result.Observation)
	}
	if response.Result.Observation.Workers[0].BuilderPackageID != "package:builder/node" {
		t.Fatalf("Worker observation lost its selected Builder: %+v", response.Result.Observation.Workers[0])
	}
	if len(response.Result.Events) != 1 || response.Result.Events[0].Type != "worker.completed" {
		t.Fatalf("missing Worker completion event: %+v", response.Result.Events)
	}
}

func TestHandlerRequiresApprovalAndKeepsObserveOutputPrivate(t *testing.T) {
	runner := &recordingRunner{output: []byte("must not cross observation boundary")}
	handler := NewHandler(Config{Runner: runner})
	apply := pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "apply", Plugin: DefaultPluginID, Kind: pluginprotocol.KindWorker, Operation: pluginprotocol.OperationApply, Command: "node"}
	if response := handler.Handle(apply); response.OK || response.Error == "" {
		t.Fatalf("expected approval error: %+v", response)
	}
	observe := pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "observe", Plugin: DefaultPluginID, Kind: pluginprotocol.KindWorker, Operation: pluginprotocol.OperationObserve}
	response := handler.Handle(observe)
	if !response.OK || response.Result == nil || response.Result.Output != "" {
		t.Fatalf("observation leaked command output: %+v", response)
	}
}

func TestHandlerRejectsPendingAuthorizationContext(t *testing.T) {
	handler := NewHandler(Config{Runner: &recordingRunner{output: []byte("should not run")}})
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "pending", Plugin: DefaultPluginID,
		Kind: pluginprotocol.KindWorker, Operation: pluginprotocol.OperationApply,
		PackageID: "package:worker/local-script", ApprovalID: "approval-1", Command: "node",
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, Decision: packageprotocol.AuthorizationPending,
			Action: "apply", Capability: "worker.apply", PackageID: "package:worker/local-script", ApprovalID: "approval-1",
		},
	}
	response := handler.Handle(request)
	if response.OK || response.Error != "Worker execution is not authorized" {
		t.Fatalf("expected pending authorization to block execution: %+v", response)
	}
}

func TestHandlerDoesNotExposeCommandFailureDetails(t *testing.T) {
	handler := NewHandler(Config{Runner: &recordingRunner{err: errors.New("/private/project: secret failure")}})
	request := pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "failed", Plugin: DefaultPluginID, Kind: pluginprotocol.KindWorker, Operation: pluginprotocol.OperationApply, ApprovalID: "approval-1", Command: "node"}
	response := handler.Handle(request)
	if response.OK || response.Error != "Worker command failed" {
		t.Fatalf("unexpected failure response: %+v", response)
	}
}

func TestHandlerHandshakeDescribesWorkerPackage(t *testing.T) {
	request := pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "handshake", Operation: pluginprotocol.OperationHandshake}
	response := NewHandler(Config{}).Handle(request)
	if !response.OK || response.Plugin == nil || len(response.Plugin.Kinds) != 1 || response.Plugin.Kinds[0] != pluginprotocol.KindWorker {
		t.Fatalf("unexpected handshake: %+v", response)
	}
}
