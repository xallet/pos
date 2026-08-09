package runtime

import (
	"net/http"
	"strings"

	"github.com/akive/xallet/backend/internal/display"
)

func (s *Server) handleDisplayArtifact(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/display/artifacts/")
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	record, ok := s.displayArtifact(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.surfaceMu.Lock()
		access := s.surfaceAccess[record.SurfaceID]
		s.surfaceMu.Unlock()
		if err := s.authorizeDisplaySurfaceAccess(record.SurfaceID, displaySurfaceGrant(access, display.DisplayGrantView), display.DisplayGrantView); err != nil {
			writeDisplaySurfaceAuthorizationError(w, err)
			return
		}
		w.Header().Set("Content-Type", record.MediaType)
		http.ServeFile(w, r, record.Path)
	case http.MethodDelete:
		if err := s.deleteDisplayArtifact(id); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
