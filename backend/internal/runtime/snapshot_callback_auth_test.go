package runtime

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSnapshotCallbackAuthRequiresVolumePrefix(t *testing.T) {
	for _, action := range []string{"receipt", "attestations"} {
		for _, prefix := range []string{"/api/volumes/v", "/api", "/v1", "/other", "/api/volumes-other/v"} {
			path := prefix + "/snapshots/s/handoffs/h/" + action
			t.Run(path, func(t *testing.T) {
				valid := prefix == "/api/volumes/v"
				matched := isSnapshotHandoffReceiptPath(path) || isSnapshotHandoffAttestationPath(path)
				if matched != valid {
					t.Fatalf("callback match = %v, want %v", matched, valid)
				}
				// Use a sentinel handler to prove that unrelated control routes
				// cannot inherit a signed callback's operator-token exemption.
				if !isControlPlanePath(path) {
					return // Not a control-plane route.
				}
				s := &Server{requireAdmin: true}
				h := s.withControlAuth(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(http.StatusNoContent)
				}))
				w := httptest.NewRecorder()
				h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
				want := http.StatusUnauthorized
				if valid {
					want = http.StatusNoContent
				}
				if w.Code != want {
					t.Fatalf("status = %d, want %d", w.Code, want)
				}
			})
		}
	}
}
