package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	catalog := NewCatalog()
	store := NewStore(HostDesktop, catalog)
	runner := &fakeRunner{}
	supervisor := NewSupervisor("/repo", HostDesktop, store, runner)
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
	catalog := NewCatalog()
	store := NewStore(HostWebExtension, catalog)
	server := NewServer(
		HostWebExtension,
		catalog,
		store,
		NewSupervisor("/repo", HostWebExtension, store, &fakeRunner{}),
	)

	req := httptest.NewRequest(http.MethodPost, "/api/workloads/whatsapp-headless/start", nil)
	res := httptest.NewRecorder()
	server.Routes().ServeHTTP(res, req)

	if res.Code != http.StatusBadGateway {
		t.Fatalf("expected unsupported workload to return 502, got %d", res.Code)
	}
}
