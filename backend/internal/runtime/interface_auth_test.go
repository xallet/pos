package runtime

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type authTestInterface struct{ prefix string }

func (p authTestInterface) Descriptor() InterfacePluginDescriptor {
	return InterfacePluginDescriptor{ID: "external-test", Prefix: p.prefix, Version: "1"}
}

func (p authTestInterface) Routes(InterfaceFacade) []InterfaceRoute {
	return []InterfaceRoute{{Pattern: p.prefix + "/", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})}}
}

func TestExternalInterfaceRoutesRequireHostAuthorization(t *testing.T) {
	for _, tc := range []struct{ prefix, path string }{
		{"/external", "/external/status"},
		{"/external", "/external/p/snapshots/s/handoffs/h/receipt"},
		{"/api", "/api/pairing/claim"},
		{"/api", "/api/loads/exec"},
		{"/v1", "/v1/pockets"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			s := &Server{requireAdmin: true, adminToken: "test-token",
				store:                NewStore(HostDesktop, NewCatalog(nil)),
				interfacePlugins:     []InterfacePlugin{authTestInterface{tc.prefix}},
				externalInterfaceIDs: map[string]struct{}{"external-test": {}},
			}
			handler := s.Routes()
			for _, token := range []string{"", "wrong", "test-token"} {
				r := httptest.NewRequest(http.MethodPost, tc.path, nil)
				if token != "" {
					r.Header.Set("Authorization", "Bearer "+token)
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				want := http.StatusUnauthorized
				if token == "test-token" {
					want = http.StatusNoContent
				}
				if w.Code != want {
					t.Fatalf("token %q: status %d, want %d", token, w.Code, want)
				}
			}
		})
	}
}

func TestExternalV1RetainsAuthenticationBootstrap(t *testing.T) {
	s := &Server{requireAdmin: true}
	for _, path := range []string{"/v1/entity/security/authentication", "/v1/entity/recovery"} {
		w := httptest.NewRecorder()
		s.withExternalInterfaceAuth("/v1", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})).ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		if w.Code != http.StatusNoContent {
			t.Fatalf("bootstrap %s: %d", path, w.Code)
		}
	}
}
