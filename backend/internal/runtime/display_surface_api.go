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
	s.surfaceAccess[handle.Surface.ID] = spec.Access
	s.surfaceMu.Unlock()
	writeJSON(w, handle.Surface, http.StatusCreated)
}

func (s *Server) handleDisplaySurface(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/display/surfaces/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	if len(parts) == 2 && parts[1] == "capture" {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		s.surfaceMu.Lock()
		handle := s.surfaces[id]
		access := s.surfaceAccess[id]
		s.surfaceMu.Unlock()
		if handle == nil {
			http.Error(w, "display surface not found", http.StatusNotFound)
			return
		}
		if !s.allowDisplayOperation(id, "capture", 60) {
			http.Error(w, "display capture rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		if err := s.authorizeDisplaySurfaceAccess(id, displaySurfaceGrant(access, display.DisplayGrantView), display.DisplayGrantView); err != nil {
			writeDisplaySurfaceAuthorizationError(w, err)
			return
		}
		if err := s.authorizeDisplaySurfaceAccess(id, displaySurfaceGrant(access, display.DisplayGrantCapture), display.DisplayGrantCapture); err != nil {
			writeDisplaySurfaceAuthorizationError(w, err)
			return
		}
		image, err := handle.Capture(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if r.URL.Query().Get("artifact") == "true" {
			artifact, err := s.saveDisplayArtifact(id, image, "image/png")
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			writeJSON(w, artifact, http.StatusCreated)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(image)
		return
	}
	if len(parts) == 2 && parts[1] == "input" {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		s.surfaceMu.Lock()
		handle := s.surfaces[id]
		access := s.surfaceAccess[id]
		s.surfaceMu.Unlock()
		if handle == nil {
			http.Error(w, "display surface not found", http.StatusNotFound)
			return
		}
		if !s.allowDisplayOperation(id, "input", 120) {
			http.Error(w, "display input rate limit exceeded", http.StatusTooManyRequests)
			return
		}
		var input NativeDisplayInput
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			http.Error(w, "invalid native display input: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.authorizeDisplaySurfaceAccess(id, displaySurfaceGrant(access, display.DisplayGrantView), display.DisplayGrantView); err != nil {
			writeDisplaySurfaceAuthorizationError(w, err)
			return
		}
		if err := s.authorizeDisplaySurfaceAccess(id, displaySurfaceGrant(access, display.DisplayGrantInput), display.DisplayGrantInput); err != nil {
			writeDisplaySurfaceAuthorizationError(w, err)
			return
		}
		if err := handle.Input(r.Context(), input); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(parts) == 2 && parts[1] == "recordings" {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var spec display.RecordingSpec
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&spec); err != nil {
			http.Error(w, "invalid display recording request: "+err.Error(), http.StatusBadRequest)
			return
		}
		recording, err := s.startDisplayRecording(r.Context(), id, spec)
		if err != nil {
			var authorizationError *DisplaySurfaceAuthorizationError
			if errors.As(err, &authorizationError) {
				http.Error(w, authorizationError.Error(), http.StatusForbidden)
				return
			}
			var capabilityError *displayRecordingCapabilityError
			if errors.As(err, &capabilityError) {
				writeJSON(w, capabilityError.Capability, http.StatusFailedDependency)
				return
			}
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, recording, http.StatusCreated)
		return
	}
	if len(parts) == 3 && parts[1] == "recordings" && parts[2] != "" {
		if r.Method != http.MethodDelete {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		recording, err := s.stopDisplayRecording(r.Context(), parts[2])
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		writeJSON(w, recording, http.StatusOK)
		return
	}
	if len(parts) != 1 {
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
	delete(s.surfaceAccess, id)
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

func writeDisplaySurfaceAuthorizationError(w http.ResponseWriter, err error) {
	var authorizationError *DisplaySurfaceAuthorizationError
	if errors.As(err, &authorizationError) {
		http.Error(w, authorizationError.Error(), http.StatusForbidden)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}
