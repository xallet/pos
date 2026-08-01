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
)

func TestDisplayEngineProviderClientLaunch(t *testing.T) {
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
			var request DisplayEngineLaunchRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode request: %v", err)
				return
			}
			_ = json.NewEncoder(w).Encode(DisplayEngineInstance{
				APIVersion: DisplayEngineProviderAPIVersion,
				InstanceID: request.InstanceID,
				Adapter:    request.Engine.Adapter,
				Status:     "running",
				Endpoints: []DisplayEngineEndpoint{{
					Name:       "cdp",
					Protocol:   "cdp",
					URL:        "http://127.0.0.1:9222",
					Visibility: "private",
				}},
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
	instance, err := client.Launch(
		context.Background(),
		DisplayEngineLaunchRequest{
			InstanceID: "browser-one",
			Engine: DisplayEngineSpec{
				Adapter: "chromium",
			},
			Environment: map[string]string{"DISPLAY": ":99"},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(instance.Endpoints) != 1 ||
		instance.Endpoints[0].Protocol != "cdp" {
		t.Fatalf("instance = %#v", instance)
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
