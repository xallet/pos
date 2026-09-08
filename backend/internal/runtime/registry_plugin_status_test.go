package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegistryStatusPreservesUnavailablePackageState(t *testing.T) {
	for _, status := range []PluginLifecycleStatus{PluginStatusConfigured, PluginStatusFailed, PluginStatusStopped} {
		t.Run(string(status), func(t *testing.T) {
			store := NewStore(HostDesktop, NewCatalog(nil))
			supervisor := NewSupervisor(t.TempDir(), HostDesktop, store, nil)
			p := NewProcessPlugin("test/status", "must-not-execute", nil, nil, t.TempDir())
			p.recordPluginFailure(errors.New("secret provider credential"))
			p.lifecycle.Status = status
			supervisor.SetPlugin(p)
			server := NewServer(HostDesktop, NewCatalog(nil), store, supervisor)
			server.SetInterfacePlugins(NewRegistryInterfacePlugin())
			handler := server.Routes()
			before := p.LifecycleState()
			for i := 0; i < 2; i++ {
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/registry/plugins/test/status/status", nil))
				if w.Code != http.StatusOK {
					t.Fatalf("status read: %d %s", w.Code, w.Body.String())
				}
				var got PluginLifecycleState
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
				if got.Status != status || got.FailureCount != before.FailureCount || strings.Contains(w.Body.String(), "secret") {
					t.Fatalf("unexpected state: %s", w.Body.String())
				}
			}
			if after := p.LifecycleState(); after.Status != before.Status || after.FailureCount != before.FailureCount {
				t.Fatalf("GET mutated lifecycle: %+v", after)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/registry/plugins/missing/status", nil))
			if w.Code != http.StatusNotFound {
				t.Fatalf("unknown Package: %d", w.Code)
			}
		})
	}
}
