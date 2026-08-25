package interactionengine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	interactionprotocol "github.com/akive/xallet/backend/protocol/interaction"
)

func TestClientLifecycle(t *testing.T) {
	observedAt := time.Now().UTC().Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/engines":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"apiVersion": APIVersion,
				"engines":    []Descriptor{{Adapter: "playwright", Available: true}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/instances":
			var request ConnectRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode connect request: %v", err)
				return
			}
			_ = json.NewEncoder(w).Encode(Instance{
				APIVersion: APIVersion, InstanceID: request.InstanceID,
				Adapter: request.Engine.Adapter, Status: "connected",
				Health: Health{Status: "connected", ObservedAt: observedAt},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/instances/browser-one/call":
			_ = json.NewEncoder(w).Encode(CallResponse{
				APIVersion: APIVersion, InstanceID: "browser-one",
				Result: json.RawMessage(`{"ok":true}`),
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/v1/instances/browser-one":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	client, err := NewClient(Config{BaseURL: server.URL, Token: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	engines, err := client.Engines(context.Background())
	if err != nil || len(engines) != 1 || engines[0].Adapter != "playwright" {
		t.Fatalf("engines = %#v, err = %v", engines, err)
	}
	instance, err := client.Connect(context.Background(), ConnectRequest{
		InstanceID: "browser-one", Engine: Spec{Adapter: "playwright"},
	})
	if err != nil || instance.Status != "connected" {
		t.Fatalf("instance = %#v, err = %v", instance, err)
	}
	response, err := client.Call(context.Background(), "browser-one", CallRequest{Method: "act"})
	if err != nil || string(response.Result) != `{"ok":true}` {
		t.Fatalf("call response = %#v, err = %v", response, err)
	}
	if err := client.Disconnect(context.Background(), "browser-one"); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
}

func TestClientRejectsRemoteHTTPWithoutExplicitAllowance(t *testing.T) {
	t.Parallel()

	_, err := NewClient(Config{
		BaseURL: "http://interaction-engine.internal:7391",
		Token:   "secret",
	})
	if err == nil {
		t.Fatal("remote HTTP provider was accepted without private-network allowance")
	}
}

func TestClientSignalWebRTC(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request CallRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode call request: %v", err)
			return
		}
		if request.Method != "webrtc.signal" {
			t.Errorf("method = %q", request.Method)
		}
		_ = json.NewEncoder(w).Encode(CallResponse{
			APIVersion: APIVersion, InstanceID: "browser-one",
			Result: json.RawMessage(`{"messages":[{"type":"answer","sessionId":"viewer-one"}]}`),
		})
	}))
	defer server.Close()

	client, err := NewClient(Config{BaseURL: server.URL, Token: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	messages, err := client.SignalWebRTC(context.Background(), "browser-one", interactionprotocol.WebRTCMessage{
		Type: "offer", SessionID: "viewer-one",
	})
	if err != nil || len(messages) != 1 || messages[0].Type != "answer" {
		t.Fatalf("messages = %#v, err = %v", messages, err)
	}
}

func TestClientPreservesContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()

	client, err := NewClient(Config{BaseURL: server.URL, Token: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = client.Engines(ctx)
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
