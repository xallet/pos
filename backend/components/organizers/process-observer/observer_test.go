package processobserver

import (
	"context"
	"encoding/json"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
	processprotocol "github.com/akive/xallet/backend/protocol/process"
)

type recordingRunner struct{}

func (recordingRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("12\n 34\nnot-a-pid\n"), nil
}

type cancellationRunner struct{}

func (cancellationRunner) Run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestHandlerReturnsOnlyTypedProcessObservation(t *testing.T) {
	handler := NewHandler(Config{Runner: recordingRunner{}, OS: "linux"})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "process-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	if !response.OK || response.Result == nil || response.Result.Output != "" {
		t.Fatalf("unexpected process response: %+v", response)
	}
	var value processprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Status != "complete" || value.Count != 2 || !value.OK || value.RequestID != "process-1" {
		t.Fatalf("unexpected typed observation: %+v", value)
	}
}

type windowsRunner struct{}

func (windowsRunner) Run(context.Context, string, ...string) ([]byte, error) {
	return []byte("31\r\n"), nil
}

func TestHandlerObservesAggregateCountOnWindows(t *testing.T) {
	handler := NewHandler(Config{OS: "windows", Runner: windowsRunner{}})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "process-win", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected Windows response: %+v", response)
	}
	var value processprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Status != "complete" || value.Count != 31 {
		t.Fatalf("expected privacy-safe Windows process count, got %+v", value)
	}
}

func TestHandleContextPropagatesPackageCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	handler := NewHandler(Config{Runner: cancellationRunner{}, OS: "linux"})
	response := handler.HandleContext(ctx, pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "process-cancel", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	if !response.OK || response.Result == nil {
		t.Fatalf("unexpected cancellation response: %+v", response)
	}
	var value processprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Status != "unavailable" || value.RequestID != "process-cancel" {
		t.Fatalf("transport cancellation was not preserved: %+v", value)
	}
}
