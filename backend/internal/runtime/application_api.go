package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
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
	writeJSON(w, map[string]any{"engines": s.engines.ProbeAll(r.Context())}, http.StatusOK)
}

func (s *Server) handleApplicationPlan(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/applications/plan" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	spec, ok := decodeApplicationSpec(w, r)
	if !ok {
		return
	}
	plan, err := s.planApplication(r, spec)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	writeJSON(w, plan, http.StatusOK)
}

func (s *Server) handleApplications(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/applications" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{"applications": s.store.ListApplications()}, http.StatusOK)
	case http.MethodPost:
		spec, ok := decodeApplicationSpec(w, r)
		if !ok {
			return
		}
		if existing, err := s.store.GetApplication(spec.Name); err == nil {
			switch existing.Status {
			case ApplicationStarting, ApplicationRunning, ApplicationStopping:
				http.Error(w, "stop the application before updating its plan", http.StatusConflict)
				return
			}
		}
		plan, err := s.planApplication(r, spec)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		record, err := s.store.SaveApplication(spec, plan)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, record, http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleApplication(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/applications/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	if len(parts) == 1 {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		record, err := s.store.GetApplication(id)
		if errors.Is(err, ErrApplicationNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, record, http.StatusOK)
		return
	}

	switch {
	case len(parts) == 2 && parts[1] == "up":
		s.handleApplicationUp(w, r, id)
	case len(parts) == 2 && parts[1] == "down":
		s.handleApplicationDown(w, r, id)
	case len(parts) == 2 && parts[1] == "instances":
		s.handleApplicationInstances(w, r, id)
	case len(parts) == 3 && parts[1] == "logs" && parts[2] != "":
		s.handleApplicationLogs(w, r, id, parts[2])
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleApplicationUp(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	record, err := s.applicationController.Up(r.Context(), id)
	if errors.Is(err, ErrApplicationNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		writeJSON(w, map[string]any{"application": record, "error": err.Error()}, http.StatusBadGateway)
		return
	}
	writeJSON(w, record, http.StatusOK)
}

func (s *Server) handleApplicationDown(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	record, err := s.applicationController.Down(r.Context(), id)
	if errors.Is(err, ErrApplicationNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		writeJSON(w, map[string]any{"application": record, "error": err.Error()}, http.StatusBadGateway)
		return
	}
	writeJSON(w, record, http.StatusOK)
}

func (s *Server) handleApplicationInstances(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	record, err := s.store.GetApplication(id)
	if errors.Is(err, ErrApplicationNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"applicationId": id,
		"status":        record.Status,
		"instances":     record.Instances,
	}, http.StatusOK)
}

func (s *Server) handleApplicationLogs(w http.ResponseWriter, r *http.Request, id, serviceID string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	tail := 200
	if value := r.URL.Query().Get("tail"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > 10000 {
			http.Error(w, "tail must be between 1 and 10000", http.StatusBadRequest)
			return
		}
		tail = parsed
	}
	logs, err := s.applicationController.Logs(r.Context(), id, serviceID, tail)
	if errors.Is(err, ErrApplicationNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{
		"applicationId": id,
		"serviceId":     serviceID,
		"logs":          logs,
	}, http.StatusOK)
}

func (s *Server) planApplication(r *http.Request, spec ApplicationSpec) (ApplicationPlan, error) {
	inventories := s.engines.List()
	if len(inventories) == 0 {
		inventories = s.engines.ProbeAll(r.Context())
	}
	return s.planner.Plan(spec, inventories)
}

func decodeApplicationSpec(w http.ResponseWriter, r *http.Request) (ApplicationSpec, bool) {
	var spec ApplicationSpec
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		http.Error(w, "invalid application payload: "+err.Error(), http.StatusBadRequest)
		return ApplicationSpec{}, false
	}
	return spec, true
}
