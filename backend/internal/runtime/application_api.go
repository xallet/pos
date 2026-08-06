package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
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

func (s *Server) handleApplicationInstanceAction(
	w http.ResponseWriter,
	r *http.Request,
	id string,
	instanceID string,
	action string,
) {
	switch action {
	case "exec":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var input struct {
			Command []string `json:"command"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || len(input.Command) == 0 {
			http.Error(w, "exec requires a non-empty command array", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		output, err := s.applicationController.Exec(ctx, id, instanceID, input.Command)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"applicationId": id, "instanceId": instanceID, "output": output}, http.StatusOK)
	case "stats":
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		stats, err := s.applicationController.Stats(r.Context(), id, instanceID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, map[string]any{"applicationId": id, "instanceId": instanceID, "stats": stats}, http.StatusOK)
	default:
		http.NotFound(w, r)
	}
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
			_ = s.publishRemoteWorkloadEndpoint(control, value.NodeID)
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
		switch r.Method {
		case http.MethodGet:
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
		case http.MethodPut:
			spec, ok := decodeApplicationSpec(w, r)
			if !ok {
				return
			}
			if spec.Name != id {
				http.Error(w, "application name must match URL id", http.StatusBadRequest)
				return
			}
			plan, err := s.planApplication(r, spec)
			if err != nil {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
			record, err := s.applicationController.Update(r.Context(), spec, plan)
			if errors.Is(err, ErrApplicationNotFound) {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			if err != nil {
				writeJSON(w, map[string]any{"application": record, "error": err.Error()}, http.StatusConflict)
				return
			}
			writeJSON(w, record, http.StatusOK)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}

	switch {
	case len(parts) == 2 && parts[1] == "up":
		s.handleApplicationUp(w, r, id)
	case len(parts) == 2 && parts[1] == "down":
		s.handleApplicationDown(w, r, id)
	case len(parts) == 2 && parts[1] == "instances":
		s.handleApplicationInstances(w, r, id)
	case len(parts) == 2 && parts[1] == "routes":
		s.handleApplicationRoutes(w, r, id)
	case len(parts) == 2 && parts[1] == "volumes":
		s.handleApplicationVolumes(w, r, id)
	case len(parts) == 2 && parts[1] == "desired":
		s.handleApplicationDesired(w, r, id)
	case len(parts) == 2 && parts[1] == "services":
		s.handleApplicationServices(w, r, id)
	case len(parts) == 4 && parts[1] == "instances" && parts[2] != "" && parts[3] != "":
		s.handleApplicationInstanceAction(w, r, id, parts[2], parts[3])
	case len(parts) == 3 && parts[1] == "logs" && parts[2] != "":
		s.handleApplicationLogs(w, r, id, parts[2])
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
	volumes, err := s.applicationController.VolumeViews(r.URL.Query().Get("applicationId"))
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
	var volume ApplicationVolumeView
	var err error
	switch r.Method {
	case http.MethodGet:
		volume, err = s.applicationController.VolumeView(id)
	case http.MethodDelete:
		volume, err = s.applicationController.DeleteVolume(r.Context(), id)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if errors.Is(err, ErrApplicationVolumeNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if errors.Is(err, ErrApplicationVolumeInUse) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, volume, http.StatusOK)
}

func (s *Server) handleApplicationVolumes(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if _, err := s.store.GetApplication(id); errors.Is(err, ErrApplicationNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	} else if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	volumes, err := s.applicationController.VolumeViews(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"applicationId": id, "volumes": volumes}, http.StatusOK)
}

func (s *Server) handleApplicationRoutes(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	routes, err := s.applicationController.GatewayRoutes(id)
	if errors.Is(err, ErrApplicationNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"applicationId": id, "routes": routes}, http.StatusOK)
}

func (s *Server) handleApplicationUp(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if _, err := s.store.SetApplicationDesired(id, ApplicationRunning); err != nil {
		if errors.Is(err, ErrApplicationNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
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
	if _, err := s.store.SetApplicationDesired(id, ApplicationStopped); err != nil {
		if errors.Is(err, ErrApplicationNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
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

func (s *Server) handleApplicationDesired(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Status ApplicationStatus `json:"status"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid desired-state payload: "+err.Error(), http.StatusBadRequest)
		return
	}
	record, err := s.store.SetApplicationDesired(id, input.Status)
	if errors.Is(err, ErrApplicationNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.supervisor.WakeReconciler()
	writeJSON(w, record, http.StatusAccepted)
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

func (s *Server) handleApplicationServices(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	views, err := s.applicationController.ServiceHealth(r.Context(), id)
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
		"services":      views,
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
