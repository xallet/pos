package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRunner struct {
	calls []string
}

func (f *fakeRunner) Run(ctx context.Context, dir string, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return []byte("ok"), nil
}

func TestServerListsCatalogAndStartsWorkload(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	runner := &fakeRunner{}
	supervisor := NewSupervisor(root, HostDesktop, store, runner)
	server := NewServer(HostDesktop, catalog, store, supervisor)

	req := httptest.NewRequest(http.MethodGet, "/api/catalog?host=desktop", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected catalog status 200, got %d", res.Code)
	}

	var catalogResponse []Manifest
	if err := json.NewDecoder(res.Body).Decode(&catalogResponse); err != nil {
		t.Fatalf("decode catalog response: %v", err)
	}
	if len(catalogResponse) == 0 {
		t.Fatal("expected desktop catalog entries")
	}

	req = httptest.NewRequest(http.MethodPost, "/api/workloads/telegram-headless/start", bytes.NewReader(nil))
	res = httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected start status 200, got %d: %s", res.Code, res.Body.String())
	}
	if len(runner.calls) != 1 {
		t.Fatalf("expected one runner call, got %d", len(runner.calls))
	}
	want := "docker compose -f docker-compose.yml up -d telegram-bot"
	if runner.calls[0] != want {
		t.Fatalf("unexpected runner call\nwant: %s\n got: %s", want, runner.calls[0])
	}

	state, ok := store.Get("telegram-headless")
	if !ok {
		t.Fatal("missing telegram state")
	}
	if state.Status != StatusRunning {
		t.Fatalf("expected telegram running, got %s", state.Status)
	}
}

func TestUnsupportedHostStartReturnsBadGateway(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostWebExtension, catalog)
	server := NewServer(
		HostWebExtension,
		catalog,
		store,
		NewSupervisor(root, HostWebExtension, store, &fakeRunner{}),
	)

	req := httptest.NewRequest(http.MethodPost, "/api/workloads/whatsapp-headless/start", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadGateway {
		t.Fatalf("expected unsupported workload to return 502, got %d", res.Code)
	}
}

func TestServerListsDynamicRegistryHosts(t *testing.T) {
	root := writeTestRegistry(t)
	catalog, err := NewCatalogFromRegistry(root)
	if err != nil {
		t.Fatalf("load registry catalog: %v", err)
	}
	store := NewStore(HostDesktop, catalog)
	server := NewServer(HostDesktop, catalog, store, NewSupervisor(root, HostDesktop, store, &fakeRunner{}))

	req := httptest.NewRequest(http.MethodGet, "/api/hosts", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("expected hosts status 200, got %d", res.Code)
	}

	var payload struct {
		Active HostKind   `json:"active"`
		Hosts  []HostKind `json:"hosts"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		t.Fatalf("decode hosts response: %v", err)
	}
	if !containsHost(payload.Hosts, HostKind("render")) {
		t.Fatalf("expected dynamic render host in %v", payload.Hosts)
	}
	if containsHost(payload.Hosts, HostKind("vercel")) {
		t.Fatalf("did not expect hardcoded vercel host in %v", payload.Hosts)
	}
}

func writeTestRegistry(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	dir := filepath.Join(root, "registry", "services")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir registry: %v", err)
	}

	writeManifest(t, dir, "telegram-headless.xallet.json", `{
  "id": "telegram-headless",
  "name": "Telegram Headless",
  "version": "0.1.0",
  "summary": "Local Telegram adapter for tests.",
  "category": "messaging",
  "capabilities": ["compose", "account-session"],
  "runners": {
    "local": {
      "driver": "compose",
      "composeFile": "docker-compose.yml",
      "services": ["telegram-bot"]
    }
  }
}`)
	writeManifest(t, dir, "whatsapp-headless.xallet.json", `{
  "id": "whatsapp-headless",
  "name": "WhatsApp Headless",
  "version": "0.1.0",
  "summary": "Local WhatsApp adapter for tests.",
  "category": "messaging",
  "capabilities": ["compose", "account-session"],
  "runners": {
    "local": {
      "driver": "compose",
      "composeFile": "docker-compose.yml",
      "services": ["whatsapp-bot"]
    }
  }
}`)
	writeManifest(t, dir, "render-webhook.xallet.json", `{
  "id": "render-webhook",
  "name": "Render Webhook",
  "version": "0.1.0",
  "summary": "Dynamic provider target for tests.",
  "category": "bot",
  "capabilities": ["serverless"],
  "runners": {
    "render": {
      "driver": "deploy-command",
      "action": "deploy",
      "cwd": "workloads/render-webhook",
      "binary": "render",
      "args": ["deploy"],
      "command": "render deploy"
    }
  }
}`)

	return root
}

func writeManifest(t *testing.T, dir string, name string, payload string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(payload), 0o644); err != nil {
		t.Fatalf("write manifest %s: %v", name, err)
	}
}

func containsHost(hosts []HostKind, target HostKind) bool {
	for _, host := range hosts {
		if host == target {
			return true
		}
	}
	return false
}
