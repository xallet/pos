package runtime

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	pluginprotocol "github.com/akive/xallet/backend/protocol/plugin"
)

func TestInterfaceCompositionRemovalRestoresConfiguredRoutes(t *testing.T) {
	registry := NewPluginRegistry()
	registry.Register(NewPersistentProcessPluginWithDescriptor("external", "unused", nil, nil, t.TempDir(), "unused.sock", pluginprotocol.Descriptor{
		ID: "external", Version: "1", Protocol: pluginprotocol.Version,
		Kinds: []pluginprotocol.Kind{pluginprotocol.KindInterface},
	}))
	s := &Server{supervisor: &Supervisor{plugins: registry}}
	s.SetInterfacePlugins(routerTestInterface{"built-in", "restored"})
	router := s.Routes()
	s.syncExternalInterfacePackages([]PluginManifest{{ID: "external", Version: "1", Kinds: []pluginprotocol.Kind{pluginprotocol.KindInterface}, Config: json.RawMessage(`{"prefix":"/test"}`)}})
	if got := s.InterfacePlugins(); len(got) != 1 || got[0].ID != "external" {
		t.Fatalf("selected: %+v", got)
	}
	s.syncExternalInterfacePackages(nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test/status", nil))
	if w.Code != http.StatusOK || w.Body.String() != "restored" {
		t.Fatalf("restoration: %d %s", w.Code, w.Body.String())
	}
}

type routerTestInterface struct{ id, body string }

func (p routerTestInterface) Descriptor() InterfacePluginDescriptor {
	return InterfacePluginDescriptor{ID: p.id, Prefix: "/test", Version: "1"}
}

func (p routerTestInterface) Routes(InterfaceFacade) []InterfaceRoute {
	return []InterfaceRoute{{Pattern: "/test/", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(p.body))
	})}}
}

func TestInterfaceRouterReplacesAndRestoresWithoutRestart(t *testing.T) {
	s := &Server{}
	s.SetInterfacePlugins(routerTestInterface{"built-in", "built-in"})
	router := s.Routes()
	check := func(want string) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test/status", nil))
		if w.Code != http.StatusOK || w.Body.String() != want {
			t.Fatalf("response %d %q, want %q", w.Code, w.Body.String(), want)
		}
	}
	check("built-in")
	for _, body := range []string{"external-v1", "external-v2"} {
		s.replaceExternalInterfaces([]InterfacePlugin{routerTestInterface{"external", body}}, map[string]struct{}{"/test": {}}, map[string]struct{}{"external": {}})
		check(body)
		if got := s.InterfacePlugins(); len(got) != 1 || got[0].ID != "external" {
			t.Fatalf("descriptors: %+v", got)
		}
	}
	s.replaceExternalInterfaces(nil, nil, nil)
	check("built-in")
	s.SetInterfacePlugins()
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test/status", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("removed interface: %d", w.Code)
	}
}

func TestInterfaceRouterConcurrentSelection(t *testing.T) {
	s := &Server{}
	s.SetInterfacePlugins(routerTestInterface{"built-in", "built-in"})
	router := s.Routes()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/test/status", nil))
				if w.Code != http.StatusOK {
					t.Errorf("request during selection: %d", w.Code)
				}
				_ = s.InterfacePlugins()
			}
		}()
	}
	for i := 0; i < 50; i++ {
		s.replaceExternalInterfaces([]InterfacePlugin{routerTestInterface{"external", "external"}}, map[string]struct{}{"/test": {}}, map[string]struct{}{"external": {}})
		s.replaceExternalInterfaces(nil, nil, nil)
	}
	wg.Wait()
}
