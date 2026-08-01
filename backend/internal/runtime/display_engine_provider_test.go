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

func TestDisplayEngineProviderClientCallAndEvents(t *testing.T) {
	t.Parallel()

	observedAt := time.Now().UTC().Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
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
}
