package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/akive/xallet/backend/internal/display"
)

func TestDisplayEngineProviderClientConnect(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer secret" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			if r.Method != http.MethodPost || r.URL.Path != "/v1/instances" {
				http.NotFound(w, r)
				return
			}
			var request DisplayEngineConnectRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode request: %v", err)
				return
			}
			if endpoint, ok := request.Target.Endpoint("cdp"); !ok ||
				endpoint.URL != "http://browser:9222" ||
				request.APIVersion != DisplayEngineProviderAPIVersion {
				t.Errorf("target = %#v", request.Target)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(DisplayEngineInstance{
				APIVersion: DisplayEngineProviderAPIVersion,
				InstanceID: request.InstanceID,
				Adapter:    request.Engine.Adapter,
				Status:     "connected",
				Health: DisplayEngineHealth{
					Status: "connected", ObservedAt: time.Now().UTC(),
				},
				Capabilities: []string{"browser.click", "browser.navigate"},
			})
		},
	))
	defer server.Close()

	client, err := NewDisplayEngineProviderClient(
		DisplayEngineProviderClientConfig{
			BaseURL: server.URL,
			Token:   "secret",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := client.Connect(
		context.Background(),
		DisplayEngineConnectRequest{
			InstanceID: "browser-one",
			Engine: DisplayEngineSpec{
				Adapter: "playwright",
			},
			Target: DisplayInteractionTarget{
				Kind: "browser",
				Endpoints: []DisplayInteractionTargetEndpoint{{
					Name: "cdp", Protocol: "cdp", URL: "http://browser:9222",
				}},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if instance.Status != "connected" || instance.Health.Status != "connected" ||
		len(instance.Capabilities) != 2 {
		t.Fatalf("instance = %#v", instance)
	}
}

func TestDisplayEngineProviderClientLifecycle(t *testing.T) {
	t.Parallel()

	observedAt := time.Now().UTC().Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/engines":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"apiVersion": DisplayEngineProviderAPIVersion,
				"engines": []DisplayEngineDescriptor{{
					Adapter: "playwright", Available: true,
					Capabilities: []string{"browser.click"},
				}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/instances/browser-one":
			_ = json.NewEncoder(w).Encode(DisplayEngineInstance{
				APIVersion: DisplayEngineProviderAPIVersion,
				InstanceID: "browser-one", Adapter: "playwright", Status: "connected",
				Health: DisplayEngineHealth{Status: "connected", ObservedAt: observedAt},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/instances/browser-one/call":
			_ = json.NewEncoder(w).Encode(DisplayEngineCallResponse{
				APIVersion: DisplayEngineProviderAPIVersion,
				InstanceID: "browser-one",
				Result:     json.RawMessage(`{"ok":true}`),
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/instances/browser-one/events":
			if r.URL.Query().Get("after") != "4" || r.URL.Query().Get("limit") != "10" {
				t.Errorf("event query = %q", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(DisplayEngineEventBatch{
				APIVersion: DisplayEngineProviderAPIVersion,
				InstanceID: "browser-one",
				Cursor:     "5",
				Events: []DisplayEngineEvent{{
					Cursor: "5", Type: "instance.connected", Status: "connected",
					OccurredAt: observedAt,
				}},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/instances/browser-one":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{
		BaseURL: server.URL, Token: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	engines, err := client.Engines(context.Background())
	if err != nil || len(engines) != 1 || engines[0].Adapter != "playwright" {
		t.Fatalf("engines = %#v, %v", engines, err)
	}
	instance, err := client.Instance(context.Background(), "browser-one")
	if err != nil || instance.Health.Status != "connected" {
		t.Fatalf("instance = %#v, %v", instance, err)
	}
	response, err := client.Call(context.Background(), "browser-one", DisplayEngineCallRequest{
		Method: "act", Params: json.RawMessage(`{"name":"browser.click"}`),
	})
	if err != nil || string(response.Result) != `{"ok":true}` {
		t.Fatalf("call response = %#v, %v", response, err)
	}
	events, err := client.Events(context.Background(), "browser-one", "4", 10)
	if err != nil || events.Cursor != "5" || len(events.Events) != 1 {
		t.Fatalf("events = %#v, %v", events, err)
	}
	if err := client.Disconnect(context.Background(), "browser-one"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
}

func TestDisplayEngineProviderClientSignalWebRTC(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/instances/browser-one/call" {
			http.NotFound(w, r)
			return
		}
		var request DisplayEngineCallRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Method != "webrtc.signal" {
			t.Fatalf("method = %q", request.Method)
		}
		var params DisplayEngineWebRTCSignalParams
		if err := json.Unmarshal(request.Params, &params); err != nil {
			t.Fatal(err)
		}
		if params.Message.Type != display.WebRTCOffer || params.Message.SessionID != "viewer-one" {
			t.Fatalf("message = %#v", params.Message)
		}
		_ = json.NewEncoder(w).Encode(DisplayEngineCallResponse{
			APIVersion: DisplayEngineProviderAPIVersion, InstanceID: "browser-one",
			Result: json.RawMessage(`{"messages":[{"type":"answer","sessionId":"viewer-one","from":"provider"}]}`),
		})
	}))
	defer server.Close()
	client, err := NewDisplayEngineProviderClient(DisplayEngineProviderClientConfig{BaseURL: server.URL, Token: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	messages, err := client.SignalWebRTC(context.Background(), "browser-one", display.WebRTCSignalingMessage{
		Type: display.WebRTCOffer, SessionID: "viewer-one", From: "viewer",
	})
	if err != nil || len(messages) != 1 || messages[0].Type != display.WebRTCAnswer {
		t.Fatalf("messages = %#v, err = %v", messages, err)
	}
}

func TestDisplayEngineProviderClientRequiresSecureRemoteTransport(t *testing.T) {
	t.Parallel()

	_, err := NewDisplayEngineProviderClient(
		DisplayEngineProviderClientConfig{
			BaseURL: "http://jangolova.internal:7391",
			Token:   "secret",
		},
	)
	if err == nil {
		t.Fatal("remote HTTP provider was accepted without private-network allowance")
	}
}

func TestDisplayEngineProviderSchemaMatchesClientVersion(t *testing.T) {
	t.Parallel()

	path := filepath.Join(
		"..",
		"..",
		"..",
		"infra",
		"protocol",
		"display-engine",
		"v1",
		"provider.schema.json",
	)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(
		string(raw),
		`"const": "`+DisplayEngineProviderAPIVersion+`"`,
	) {
		t.Fatalf(
			"provider schema does not contain API version %q",
			DisplayEngineProviderAPIVersion,
		)
	}
	if strings.Contains(strings.ToLower(string(raw)), "jangolova") {
		t.Fatal("provider-neutral schema names a specific implementation")
	}
}
