package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

func (s *Server) handleOCIDisplaySessions(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/display/sessions" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var spec OCIDisplaySessionSpec
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		http.Error(w, "invalid OCI display session request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := spec.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	session, err := s.startOCIDisplaySession(r.Context(), spec)
	if err != nil {
		var authorizationError *DisplayAudioAuthorizationError
		if errors.As(err, &authorizationError) {
			http.Error(w, authorizationError.Error(), http.StatusForbidden)
			return
		}
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, session, http.StatusCreated)
}

func (s *Server) handleOCIDisplaySession(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/display/sessions/")
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		session, err := s.observeOCIDisplaySession(r.Context(), id)
		if err != nil && session.ID == "" {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, session, http.StatusOK)
		return
	}
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", http.MethodGet+", "+http.MethodDelete)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := s.stopOCIDisplaySession(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
