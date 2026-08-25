package interactionengineorganizer

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	interactionprotocol "github.com/akive/xallet/backend/protocol/interaction"
	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestHandlerConnectsThroughProviderAndReturnsTypedInstance(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("authorization header = %q", request.Header.Get("Authorization"))
		}
		if request.URL.Path != "/v1/instances" || request.Method != http.MethodPost {
			t.Fatalf("provider request = %s %s", request.Method, request.URL.Path)
		}
		body, _ := json.Marshal(interactionprotocol.Instance{
			APIVersion: interactionprotocol.ProviderAPIVersion, InstanceID: "instance-1", Adapter: "browser",
			Status: "connected", Health: interactionprotocol.Health{Status: "healthy", ObservedAt: time.Unix(10, 0).UTC()},
		})
		return response(http.StatusOK, body), nil
	})}

	action := interactionprotocol.NewRequest("connect-1", interactionprotocol.OperationConnect, "http://provider.test")
	action.Connect = &interactionprotocol.ConnectRequest{InstanceID: "instance-1", Engine: interactionprotocol.Spec{Adapter: "browser"}, Target: interactionprotocol.Target{Kind: "web"}}
	payload, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	handler := NewHandler(Config{Token: "secret", HTTPClient: client, AllowInsecureHTTP: true})
	response := handler.Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "connect-1", Operation: pluginprotocol.OperationApply,
		Surface: pluginprotocol.SurfaceAction, Plugin: DefaultPluginID, PackageID: DefaultPluginID,
		Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
	if !response.OK || response.Result == nil {
		t.Fatalf("response = %#v", response)
	}
	var value interactionprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if err := value.Validate(); err != nil {
		t.Fatal(err)
	}
	if value.Instance == nil || value.Instance.InstanceID != "instance-1" {
		t.Fatalf("typed response = %#v", value)
	}
}

func TestHandlerPreservesProviderHTTPStatusInTypedError(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return response(http.StatusNotFound, nil), nil
	})}
	action := interactionprotocol.NewRequest("instance-1", interactionprotocol.OperationInstance, "http://provider.test")
	action.InstanceID = "instance-1"
	payload, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	response := NewHandler(Config{Token: "secret", HTTPClient: client, AllowInsecureHTTP: true}).Handle(pluginprotocol.Request{
		Protocol: pluginprotocol.Version, RequestID: "instance-1", Operation: pluginprotocol.OperationObserve,
		Surface: pluginprotocol.SurfaceObservation, Plugin: DefaultPluginID, PackageID: DefaultPluginID,
		Kind: pluginprotocol.KindOrganizer, Intent: payload,
	})
	if response.OK || response.Result == nil {
		t.Fatalf("response = %#v", response)
	}
	var value interactionprotocol.Response
	if err := json.Unmarshal(response.Result.Payload, &value); err != nil {
		t.Fatal(err)
	}
	if value.StatusCode != http.StatusNotFound || value.OK {
		t.Fatalf("typed error = %#v", value)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func response(status int, body []byte) *http.Response {
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status),
		Body:   io.NopCloser(strings.NewReader(string(body))),
		Header: make(http.Header),
	}
}
