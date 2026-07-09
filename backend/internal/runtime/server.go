package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Server struct {
	host       HostKind
	catalog    Catalog
	store      *Store
	supervisor *Supervisor
}

func NewServer(host HostKind, catalog Catalog, store *Store, supervisor *Supervisor) *Server {
	return &Server{
		host:       host,
		catalog:    catalog,
		store:      store,
		supervisor: supervisor,
	}
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/api/hosts", s.handleHosts)
	mux.HandleFunc("/api/catalog", s.handleCatalog)
	mux.HandleFunc("/api/events", s.handleEvents)
	mux.HandleFunc("/api/adapters/", s.handleAdapter)
	mux.HandleFunc("/api/workloads", s.handleWorkloads)
	mux.HandleFunc("/api/workloads/", s.handleWorkload)
	return withCORS(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true, "service": "xalletd", "host": s.host}, http.StatusOK)
}

func (s *Server) handleHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"active": s.host,
		"hosts":  s.catalog.Hosts(s.host),
	}, http.StatusOK)
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	host := HostKind(r.URL.Query().Get("host"))
	if host == "" {
		writeJSON(w, s.catalog.List(), http.StatusOK)
		return
	}
	writeJSON(w, s.catalog.ForHost(host), http.StatusOK)
}

func (s *Server) handleWorkloads(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/workloads" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	views := make([]WorkloadView, 0)
	for _, workload := range s.catalog.List() {
		state, _ := s.store.Get(workload.ID)
		views = append(views, WorkloadView{Manifest: workload, State: state})
	}
	writeJSON(w, views, http.StatusOK)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/events" {
		http.NotFound(w, r)
		return
	}

	switch r.Method {
	case http.MethodGet:
		limit := 100
		if raw := r.URL.Query().Get("limit"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 0 {
				http.Error(w, "invalid limit", http.StatusBadRequest)
				return
			}
			limit = parsed
		}
		writeJSON(w, map[string]any{"events": s.store.ListEvents(limit)}, http.StatusOK)
	case http.MethodPost:
		s.ingestEvent(w, r, "")
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleAdapter(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/adapters/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] != "events" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.ingestEvent(w, r, parts[0])
}

func (s *Server) ingestEvent(w http.ResponseWriter, r *http.Request, adapterID string) {
	var input ChannelEventInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid event payload", http.StatusBadRequest)
		return
	}
	if adapterID != "" {
		input.AdapterID = adapterID
	}
	if input.AdapterID == "" {
		http.Error(w, "adapterId is required", http.StatusBadRequest)
		return
	}
	if input.Provider == "" {
		http.Error(w, "provider is required", http.StatusBadRequest)
		return
	}
	event := s.store.IngestEvent(input)
	writeJSON(w, event, http.StatusCreated)
}

func (s *Server) handleWorkload(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/workloads/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}

	workload, ok := s.catalog.Get(parts[0])
	if !ok {
		http.Error(w, "workload not found", http.StatusNotFound)
		return
	}

	if len(parts) == 1 && r.Method == http.MethodGet {
		state, _ := s.store.Get(workload.ID)
		writeJSON(w, WorkloadView{Manifest: workload, State: state}, http.StatusOK)
		return
	}
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}

	switch parts[1] {
	case "status":
		s.handleStatus(w, r, workload)
	case "logs":
		s.handleLogs(w, r, workload)
	case "start":
		s.handleAction(w, r, workload, "start")
	case "stop":
		s.handleAction(w, r, workload, "stop")
	case "restart":
		s.handleAction(w, r, workload, "restart")
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request, workload Manifest) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	state, _ := s.store.Get(workload.ID)
	writeJSON(w, state, http.StatusOK)
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request, workload Manifest) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	state, _ := s.store.Get(workload.ID)
	writeJSON(w, map[string]any{"workloadId": workload.ID, "logs": state.Logs}, http.StatusOK)
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request, workload Manifest, action string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	var (
		state State
		err   error
	)
	switch action {
	case "start":
		state, err = s.supervisor.Start(ctx, workload)
	case "stop":
		state, err = s.supervisor.Stop(ctx, workload)
	case "restart":
		state, err = s.supervisor.Restart(ctx, workload)
	}
	if err != nil {
		writeJSON(w, map[string]any{"state": state, "error": err.Error()}, http.StatusBadGateway)
		return
	}
	writeJSON(w, state, http.StatusOK)
}

func writeJSON(w http.ResponseWriter, payload any, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); allowedCORSOrigin(origin) {
			if origin != "" {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func allowedCORSOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	return strings.HasPrefix(origin, "http://localhost:") ||
		strings.HasPrefix(origin, "http://127.0.0.1:") ||
		strings.HasPrefix(origin, "wails://")
}
