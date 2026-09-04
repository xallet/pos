package scriptrunner

import (
	"context"
	"errors"
	"testing"
	"time"

	packageprotocol "github.com/akive/xallet/backend/protocol"
	hostprotocol "github.com/akive/xallet/backend/protocol/host"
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
		PackageID: DefaultPluginID, NodeID: "node:main", WorkerID: "worker:script/one", BuilderPackageID: "package:builder/node", ApprovalID: "approval-1",
		LoadID: "load:script/one", WorkDir: "/private/project", Command: "node", Args: []string{"index.js"},
	}
	approveRequest(&request)
	response := handler.Handle(request)
	if !response.OK || response.Result == nil || response.Result.Status != "completed" {
		t.Fatalf("unexpected response: %+v", response)
	}
	if response.Result.Output != "script result" {
		t.Fatalf("unexpected action output: %q", response.Result.Output)
	}
	if runner.directory != "/private/project" || runner.command != "/private/node" || len(runner.args) != 1 || runner.args[0] != "index.js" {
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
		Kind: pluginprotocol.KindWorker, Operation: pluginprotocol.OperationApply, NodeID: "node:main", WorkerID: "worker:pending",
		PackageID: DefaultPluginID, ApprovalID: "approval-1", Command: "node",
		Authorization: &packageprotocol.AuthorizationContext{
			Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: "pending", Decision: packageprotocol.AuthorizationPending,
			Action: "apply", Capability: "worker.apply", PackageID: DefaultPluginID, NodeID: "node:main", WorkerID: "worker:pending", ApprovalID: "approval-1",
			CapabilityContext: []string{string(hostprotocol.CapabilityProcessSpawn)},
		},
	}
	response := handler.Handle(request)
	if response.OK || response.Error != "Worker execution is not authorized" {
		t.Fatalf("expected pending authorization to block execution: %+v", response)
	}
}

func TestHandlerDoesNotExposeCommandFailureDetails(t *testing.T) {
	handler := NewHandler(Config{Runner: &recordingRunner{err: errors.New("/private/project: secret failure")}})
	request := pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "failed", Plugin: DefaultPluginID, PackageID: DefaultPluginID, NodeID: "node:main", WorkerID: "worker:failed", LoadID: "load:failed", Kind: pluginprotocol.KindWorker, Operation: pluginprotocol.OperationApply, ApprovalID: "approval-1", Command: "node"}
	approveRequest(&request)
	response := handler.Handle(request)
	if response.OK || response.Error != "Worker command failed" {
		t.Fatalf("unexpected failure response: %+v", response)
	}
}

func approvedAuthorization(request pluginprotocol.Request) *packageprotocol.AuthorizationContext {
	return &packageprotocol.AuthorizationContext{
		Protocol: packageprotocol.AuthorizationProtocolVersion, RequestID: request.RequestID,
		Decision: packageprotocol.AuthorizationApproved, Action: request.Operation, Capability: "worker." + request.Operation,
		PackageID: request.PackageID, NodeID: request.NodeID, WorkerID: request.WorkerID, BuilderPackageID: request.BuilderPackageID,
		PocketID: request.PocketID, ItemID: request.ItemID, ApprovalID: request.ApprovalID,
		CapabilityContext: []string{string(hostprotocol.CapabilityProcessSpawn)},
	}
}

func approveRequest(request *pluginprotocol.Request) {
	request.Authorization = approvedAuthorization(*request)
	hostRequest := hostprotocol.EnforcementRequest{
		Protocol: hostprotocol.Version, RequestID: request.Authorization.RequestID, Operation: hostprotocol.OperationEnforce,
		Capability: hostprotocol.CapabilityProcessSpawn, PackageID: request.PackageID, NodeID: request.NodeID,
		WorkerID: request.WorkerID, PocketID: request.PocketID, ItemID: request.ItemID, LoadID: request.LoadID,
		Authorization: *request.Authorization,
		Process:       &hostprotocol.ProcessIntent{Command: request.Command, Args: append([]string(nil), request.Args...), WorkDir: request.WorkDir},
	}
	permit, err := hostprotocol.NewCapabilityPermit(hostRequest, time.Now().UTC(), time.Minute)
	if err != nil {
		panic(err)
	}
	permit.NativeTarget = "/private/node"
	permit.NativeWorkDir = "/private/project"
	request.HostDecisions = []hostprotocol.EnforcementDecision{{
		Protocol: hostprotocol.Version, RequestID: hostRequest.RequestID, Capability: hostRequest.Capability,
		Allowed: true, Code: "host.process.allowed", Reason: "allowed for test", EnforcedAt: time.Now().UTC(), Permit: &permit,
	}}
}

func TestHandlerHandshakeDescribesWorkerPackage(t *testing.T) {
	request := pluginprotocol.Request{Protocol: pluginprotocol.Version, RequestID: "handshake", Operation: pluginprotocol.OperationHandshake}
	response := NewHandler(Config{}).Handle(request)
	if !response.OK || response.Plugin == nil || len(response.Plugin.Kinds) != 1 || response.Plugin.Kinds[0] != pluginprotocol.KindWorker {
		t.Fatalf("unexpected handshake: %+v", response)
	}
}
