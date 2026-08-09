package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/akive/xallet/backend/internal/display"
)

func (s *Server) handleDisplayViewers(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/display/viewers" || r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var spec display.ViewerSessionSpec
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		http.Error(w, "invalid display viewer request: "+err.Error(), http.StatusBadRequest)
		return
	}
	session, err := s.openDisplayViewer(r.Context(), spec)
	if err != nil {
		var authorizationError *DisplaySurfaceAuthorizationError
		if errors.As(err, &authorizationError) {
			http.Error(w, authorizationError.Error(), http.StatusForbidden)
			return
		}
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, session, http.StatusCreated)
}

func (s *Server) handleDisplayViewer(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/display/viewers/"), "/")
	id := parts[0]
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	if len(parts) == 2 && parts[1] == "signaling" {
		if r.Method == http.MethodPost {
			var message display.WebRTCSignalingMessage
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512*1024))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&message); err != nil {
				http.Error(w, "invalid WebRTC signaling message: "+err.Error(), http.StatusBadRequest)
				return
			}
			if message.SessionID == "" {
				message.SessionID = id
			}
			if err := s.enqueueWebRTCMessage(message); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if r.Method == http.MethodGet {
			messages := s.dequeueWebRTCMessages(id, 100)
			writeJSON(w, map[string]any{"messages": messages}, http.StatusOK)
			return
		}
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if len(parts) != 1 {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		s.viewerMu.Lock()
		session, ok := s.displayViewers[id]
		s.viewerMu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, session, http.StatusOK)
	case http.MethodDelete:
		if err := s.closeDisplayViewer(id); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
