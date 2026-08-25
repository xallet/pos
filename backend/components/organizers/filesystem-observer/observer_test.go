package filesystemobserver

import (
	"context"
	"encoding/json"
	"testing"

	filesystemprotocol "github.com/akive/xallet/backend/protocol/filesystem"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

type fakeUsageObserver struct{}

func (fakeUsageObserver) Usage(context.Context, string) (int64, bool) { return 8192, true }

func TestHandlerReturnsOnlyTypedFilesystemUsage(t *testing.T) {
	handler := NewHandler(Config{Observer: fakeUsageObserver{}})
	input := filesystemprotocol.NewRequest("filesystem:usage", "/private/path")
	payload, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	request := pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "plugin:usage", Operation: pluginprotocol.OperationObserve,
		Surface: pluginprotocol.SurfaceObservation, Plugin: DefaultPluginID, PackageID: DefaultPluginID,
		Kind: pluginprotocol.KindOrganizer, Intent: payload,
	}
	response := handler.Handle(request)
	if !response.OK || response.Result == nil || response.Result.Output != "" {
		t.Fatalf("unexpected filesystem response: %+v", response)
	}
	var result filesystemprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &result); err != nil {
		t.Fatalf("decode filesystem response: %v", err)
	}
	if result.UsedBytes != 8192 || !result.Available || result.RequestID != input.RequestID {
		t.Fatalf("unexpected filesystem usage: %+v", result)
	}
}

func TestFilesystemRequestRejectsEmptyPath(t *testing.T) {
	request := filesystemprotocol.NewRequest("request", "")
	if err := request.Validate(); err == nil {
		t.Fatal("expected empty filesystem path to fail validation")
	}
}
