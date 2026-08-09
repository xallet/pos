package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type driveCreateRequest struct {
	Provider          string   `json:"provider"`
	ProviderAccountID string   `json:"providerAccountId"`
	Name              string   `json:"name"`
	RootFolder        string   `json:"rootFolder"`
	SecretRef         string   `json:"secretRef"`
	Capabilities      []string `json:"capabilities"`
}

func (s *Server) handleDrives(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/drives" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{"drives": s.supervisor.ListDrives()}, http.StatusOK)
	case http.MethodPost:
		var body driveCreateRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid drive request: "+err.Error(), http.StatusBadRequest)
			return
		}
		drive, err := s.supervisor.CreateDrive(r.Context(), body.Provider, body.Name, body.RootFolder, body.SecretRef, body.Capabilities)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, map[string]any{"drive": drive}, http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDrive(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/drives/"), "/")
	switch r.Method {
	case http.MethodGet:
		drive, err := s.supervisor.GetDrive(id)
		if err != nil {
			s.driveError(w, err)
			return
		}
		writeJSON(w, map[string]any{"drive": drive}, http.StatusOK)
	case http.MethodDelete:
		if err := s.supervisor.DeleteDrive(r.Context(), id); err != nil {
			s.driveError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) driveError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrDriveNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, ErrDriveInUse):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
