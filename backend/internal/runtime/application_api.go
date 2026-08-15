package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

func (s *Server) handleEngines(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/engines" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	inventories := s.engines.List()
	if len(inventories) == 0 {
		inventories = s.engines.ProbeAll(r.Context())
	}
	s.publishRuntimeInventory(inventories)
	writeJSON(w, map[string]any{"engines": inventories}, http.StatusOK)
}

func (s *Server) handleEngineProbe(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/engines/probe" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	inventories := s.engines.ProbeAll(r.Context())
	s.publishRuntimeInventory(inventories)
	writeJSON(w, map[string]any{"engines": inventories}, http.StatusOK)
}

func (s *Server) publishRuntimeInventory(inventories []EngineInventory) {
	if control := s.store.ControlPlane(); control != nil {
		value, err := control.PublishLocalRuntimeInventory(inventories)
		if err == nil {
			_ = s.publishRemoteLoadEndpoint(control, value.NodeID)
		}
	}
}

func (s *Server) handleEngineOperation(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/engines/"), "/"), "/")
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	engineID := EngineID(parts[0])
	engine, ok := s.containerEngines.Get(engineID)
	if !ok {
		http.Error(w, "container engine not found", http.StatusNotFound)
		return
	}
	switch parts[1] {
	case "login":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var input struct {
			Registry string `json:"registry"`
			Username string `json:"username"`
			Password string `json:"password"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			http.Error(w, "invalid registry credentials", http.StatusBadRequest)
			return
		}
		authenticator, ok := engine.(ContainerRegistryAuthenticator)
		if !ok {
			http.Error(w, "engine does not support registry authentication", http.StatusNotImplemented)
			return
		}
		if err := authenticator.Login(r.Context(), input.Registry, input.Username, input.Password); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"engineId": engineID, "registry": input.Registry, "authenticated": true}, http.StatusOK)
	case "events":
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		operator, ok := engine.(ContainerOperator)
		if !ok {
			http.Error(w, "engine does not support events", http.StatusNotImplemented)
			return
		}
		since := r.URL.Query().Get("since")
		until := r.URL.Query().Get("until")
		if until == "" {
			until = time.Now().UTC().Format(time.RFC3339Nano)
		}
		output, err := operator.Events(r.Context(), since, until)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"engineId": engineID, "events": output}, http.StatusOK)
	case "prune-images", "prune-volumes":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var input struct {
			Confirm bool `json:"confirm"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !input.Confirm {
			http.Error(w, "prune requires {\"confirm\":true}", http.StatusBadRequest)
			return
		}
		operator, ok := engine.(ContainerOperator)
		if !ok {
			http.Error(w, "engine does not support pruning", http.StatusNotImplemented)
			return
		}
		var output string
		var err error
		if parts[1] == "prune-images" {
			output, err = operator.PruneImages(r.Context())
		} else {
			output, err = operator.PruneVolumes(r.Context())
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"engineId": engineID, "output": output}, http.StatusOK)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleVolumes(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/volumes" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	volumes, err := s.pocketController.VolumeViews(r.URL.Query().Get("applicationId"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"volumes": volumes}, http.StatusOK)
}

func (s *Server) handleVolume(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/volumes/"), "/")
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
	var volume PocketVolumeView
	var err error
	switch r.Method {
	case http.MethodGet:
		volume, err = s.pocketController.VolumeView(id)
	case http.MethodDelete:
		volume, err = s.pocketController.DeleteVolume(r.Context(), id)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if errors.Is(err, ErrPocketVolumeNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if errors.Is(err, ErrPocketVolumeInUse) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, volume, http.StatusOK)
}
