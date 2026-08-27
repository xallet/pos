package processrunner

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	processprotocol "github.com/akive/xallet/backend/protocol/process"
)

type fakeStarter struct {
	mu      sync.Mutex
	starts  int
	process *fakeProcess
}

func (s *fakeStarter) Start(context.Context, string, string, []string) (NativeProcess, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.starts++
	if s.process == nil {
		s.process = &fakeProcess{pid: 7021, alive: true}
	}
	return s.process, nil
}

type fakeProcess struct {
	mu       sync.Mutex
	pid      int
	alive    bool
	stopCall int
	code     *int
}

func (p *fakeProcess) PID() int { return p.pid }

func (p *fakeProcess) Identity() string { return "fake-process-identity" }

func (p *fakeProcess) Alive() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.alive
}

func (p *fakeProcess) Wait() error { return nil }

func (p *fakeProcess) Stop(context.Context, time.Duration) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopCall++
	p.alive = false
	code := 0
	p.code = &code
	return nil
}

func (p *fakeProcess) ExitCode() *int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.code == nil {
		return nil
	}
	value := *p.code
	return &value
}

func processRequest(operation string) pluginprotocol.Request {
	return pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "process-request:" + operation,
		Operation: operation, Surface: pluginprotocol.SurfaceForOperation(operation),
		Plugin: DefaultPluginID, PackageID: DefaultPluginID, WorkerID: "worker:example",
		BuilderPackageID: "package:builder/process",
		LoadID:           "load:example", Kind: pluginprotocol.KindWorker,
		ApprovalID: "approval:example", Command: "example-server", Args: []string{"--serve"},
		WorkDir: "/tmp/example",
	}
}

func TestHandlerOwnsLongRunningProcessLifecycle(t *testing.T) {
	starter := &fakeStarter{}
	handler := NewHandler(Config{Starter: starter})

	started := handler.Handle(processRequest(pluginprotocol.OperationApply))
	if !started.OK || started.Result == nil || started.Result.Status != "running" {
		t.Fatalf("expected running Worker result, got %+v", started)
	}
	if len(started.Result.Events) != 1 || started.Result.Events[0].Type != "worker.started" {
		t.Fatalf("expected typed start event, got %+v", started.Result.Events)
	}
	var lifecycle processprotocol.LifecycleResponse
	if err := json.Unmarshal(started.Result.Payload, &lifecycle); err != nil {
		t.Fatalf("decode lifecycle response: %v", err)
	}
	if lifecycle.PID != 7021 || lifecycle.Identity != "fake-process-identity" || !lifecycle.Alive {
		t.Fatalf("unexpected lifecycle response: %+v", lifecycle)
	}
	if starter.starts != 1 {
		t.Fatalf("expected one native start, got %d", starter.starts)
	}
	if started.Result.Observation == nil || len(started.Result.Observation.Workers) != 1 || started.Result.Observation.Workers[0].BuilderPackageID != "package:builder/process" {
		t.Fatalf("process Worker observation lost its selected Builder: %+v", started.Result.Observation)
	}

	observed := handler.Handle(processRequest(pluginprotocol.OperationObserve))
	if !observed.OK || observed.Result == nil || observed.Result.Status != "running" {
		t.Fatalf("expected running observation, got %+v", observed)
	}
	startedAgain := handler.Handle(processRequest(pluginprotocol.OperationApply))
	if !startedAgain.OK || starter.starts != 1 {
		t.Fatalf("repeated apply started a duplicate process: %+v starts=%d", startedAgain, starter.starts)
	}

	stopped := handler.Handle(processRequest(pluginprotocol.OperationRemove))
	if !stopped.OK || stopped.Result == nil || stopped.Result.Status != "stopped" {
		t.Fatalf("expected stopped Worker result, got %+v", stopped)
	}
	if len(stopped.Result.Events) != 1 || stopped.Result.Events[0].Type != "worker.stopped" {
		t.Fatalf("expected typed stop event, got %+v", stopped.Result.Events)
	}
	if starter.process.stopCall != 1 || starter.process.Alive() {
		t.Fatalf("expected one native stop, calls=%d alive=%v", starter.process.stopCall, starter.process.Alive())
	}
}

func TestHandlerReportsDeclarativeTargetPackageSeparately(t *testing.T) {
	request := processRequest(pluginprotocol.OperationApply)
	request.TargetPackageID = "package:worker/jangolova"
	response := NewHandler(Config{Starter: &fakeStarter{}}).Handle(request)
	if !response.OK || response.Result == nil || response.Result.Observation == nil {
		t.Fatalf("unexpected target Package response: %+v", response)
	}
	workers := response.Result.Observation.Workers
	if len(workers) != 1 || workers[0].PackageID != request.TargetPackageID {
		t.Fatalf("Worker observation should use target Package identity: %+v", workers)
	}
	if len(response.Result.Events) != 1 || response.Result.Events[0].PackageID != request.PackageID {
		t.Fatalf("Worker event should retain implementation Package identity: %+v", response.Result.Events)
	}
}

func TestHandlerRequiresApprovalForProcessStart(t *testing.T) {
	handler := NewHandler(Config{Starter: &fakeStarter{}})
	request := processRequest(pluginprotocol.OperationApply)
	request.ApprovalID = ""
	response := handler.Handle(request)
	if response.OK || response.Error == "" {
		t.Fatalf("expected approval failure, got %+v", response)
	}
}

func TestHandlerRejectsInvalidLifecycleOperation(t *testing.T) {
	request := processprotocol.NewLifecycleRequest("request", processprotocol.OperationStart)
	if err := request.Validate(); err != nil {
		t.Fatal(err)
	}
	request.Operation = "invalid"
	if err := request.Validate(); err == nil {
		t.Fatal("expected invalid lifecycle operation to fail validation")
	}
}
