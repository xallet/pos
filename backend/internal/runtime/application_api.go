package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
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
	id := strings.TrimPrefix(r.URL.Path, "/api/applications/")
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}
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
