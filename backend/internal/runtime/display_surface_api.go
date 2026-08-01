package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/akive/xallet/backend/internal/display"
)

func (s *Server) handleDisplaySurfaces(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/display/surfaces" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var spec display.SurfaceSpec
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		http.Error(w, "invalid display surface request: "+err.Error(), http.StatusBadRequest)
		return
	}
	s.surfaceMu.Lock()
	_, exists := s.surfaces[spec.ID]
	s.surfaceMu.Unlock()
	if exists {
		http.Error(w, "display surface already exists", http.StatusConflict)
		return
	}
	handle, err := s.surfaceRuntime.Open(r.Context(), spec)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.surfaceMu.Lock()
	s.surfaces[handle.Surface.ID] = handle
	s.surfaceMu.Unlock()
	writeJSON(w, handle.Surface, http.StatusCreated)
}

func (s *Server) handleDisplaySurface(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/display/surfaces/")
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", http.MethodDelete)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.surfaceMu.Lock()
	handle := s.surfaces[id]
	delete(s.surfaces, id)
	s.surfaceMu.Unlock()
	if handle != nil {
		if err := handle.Close(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	manifest, ok := s.store.GetRuntimeManifest(displaySurfaceWorkloadID(id))
	if !ok || manifest.Category != "display-surface" {
		http.Error(w, "display surface not found", http.StatusNotFound)
		return
	}
	if _, err := s.supervisor.Stop(r.Context(), manifest); err != nil &&
		!errors.Is(err, ErrApplicationNotFound) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
