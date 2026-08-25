package displayobserver

import (
	"encoding/json"
	"testing"

	displayprotocol "github.com/akive/xallet/backend/protocol/display"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerReturnsTypedDisplayObservation(t *testing.T) {
	handler := NewHandler(Config{
		OS: "windows", LookupEnv: func(key string) (string, bool) {
			if key == "SESSIONNAME" {
				return "Console", true
			}
			return "", false
		},
		LookPath: func(string) (string, error) { return "ffmpeg", nil },
		Stat:     func(string) error { return errMissing },
	})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "display-1", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	if !response.OK || response.Result == nil || response.Result.Output != "" {
		t.Fatalf("unexpected display response: %+v", response)
	}
	var value displayprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Platform != "windows" || !value.Native || value.RequestID != "display-1" || value.Recording.Status != "ready" {
		t.Fatalf("unexpected typed display observation: %+v", value)
	}
}

func TestHandlerReportsUnsupportedPlatformWithoutRawDetails(t *testing.T) {
	handler := NewHandler(Config{OS: "plan9", Stat: func(string) error { return errMissing }})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "display-2", Operation: pluginprotocol.OperationObserve,
		Plugin: DefaultPluginID, Kind: pluginprotocol.KindOrganizer,
	})
	var value displayprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.Native || value.Recording.Status != "unsupported" || value.Error != "" {
		t.Fatalf("unexpected unsupported display observation: %+v", value)
	}
}

var errMissing = errSentinel{}

type errSentinel struct{}

func (errSentinel) Error() string { return "missing" }
