package runtime

import (
	"context"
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
	_ = s.publishRuntimeInventory(r.Context(), inventories)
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
	if err := s.publishRuntimeInventory(r.Context(), inventories); err != nil {
		http.Error(w, "refresh Computer inventory: "+err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"engines": inventories}, http.StatusOK)
}

func (s *Server) publishRuntimeInventory(ctx context.Context, inventories []EngineInventory) error {
	control := s.store.ControlPlane()
	if control == nil {
		return nil
	}
	value, err := control.PublishLocalRuntimeInventoryContext(ctx, inventories)
	if err != nil {
		return err
	}
	value, err = control.ObserveLocalOCIResources(ctx, s.containerEngines)
	if err != nil {
		return err
	}
	_ = s.publishRemoteLoadEndpoint(control, value.NodeID)
	// A newly observed OCI runtime can make a blocked Pocket runnable, or
	// make its current execution foundation unavailable. Do not wait for
	// the periodic tick after an explicit engine refresh.
	s.supervisor.WakeReconciler()
	return nil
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
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/volumes/"), "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	if len(parts) == 3 && parts[1] == "snapshots" && parts[2] == "import" {
		s.handleVolumeSnapshotImport(w, r, id)
		return
	}
	if len(parts) == 4 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoff-attestations" {
		s.handleVolumeSnapshotHandoffSubmission(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "snapshots" {
		s.handleVolumeSnapshots(w, r, id)
		return
	}
	if len(parts) == 4 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "restore" {
		s.handleVolumeSnapshotRestore(w, r, id, parts[2])
		return
	}
	if len(parts) == 4 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" {
		s.handleVolumeSnapshotHandoffs(w, r, id, parts[2])
		return
	}
	if len(parts) == 5 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" {
		s.handleVolumeSnapshotHandoff(w, r, id, parts[2], parts[4])
		return
	}
	if len(parts) == 6 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" && parts[5] == "receipt" {
		s.handleVolumeSnapshotHandoffReceipt(w, r, id, parts[2], parts[4])
		return
	}
	if len(parts) == 6 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" && parts[5] == "attestations" {
		s.handleVolumeSnapshotHandoffAttestations(w, r, id, parts[2], parts[4])
		return
	}
	if len(parts) != 1 {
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

func (s *Server) handleVolumeSnapshots(w http.ResponseWriter, r *http.Request, volumeID string) {
	var (
		result any
		err    error
	)
	switch r.Method {
	case http.MethodGet:
		result, err = s.pocketController.VolumeSnapshots(volumeID)
	case http.MethodPost:
		result, err = s.pocketController.CreateVolumeSnapshot(r.Context(), volumeID)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.writeVolumeSnapshotResult(w, result, err)
}

func (s *Server) handleVolumeSnapshotImport(w http.ResponseWriter, r *http.Request, volumeID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input PocketVolumeSnapshotImportInput
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := s.pocketController.ImportVolumeSnapshot(r.Context(), volumeID, input)
	s.writeVolumeSnapshotResult(w, result, err)
}

func (s *Server) handleVolumeSnapshotHandoffSubmission(w http.ResponseWriter, r *http.Request, volumeID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	var input PocketVolumeSnapshotHandoffSubmitInput
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := control.SubmitVolumeSnapshotHandoffAttestation(r.Context(), volumeID, input)
	s.writeVolumeSnapshotResult(w, result, err)
}

func (s *Server) handleVolumeSnapshotRestore(w http.ResponseWriter, r *http.Request, volumeID, snapshotID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	result, err := s.pocketController.RestoreVolumeSnapshot(r.Context(), volumeID, snapshotID)
	s.writeVolumeSnapshotResult(w, result, err)
}

func (s *Server) handleVolumeSnapshotHandoffs(w http.ResponseWriter, r *http.Request, volumeID, snapshotID string) {
	var (
		result any
		err    error
	)
	switch r.Method {
	case http.MethodGet:
		result, err = s.pocketController.VolumeSnapshotHandoffs(volumeID, snapshotID)
	case http.MethodPost:
		var input PocketVolumeSnapshotHandoffInput
		if !decodeBody(w, r, &input) {
			return
		}
		result, err = s.pocketController.RequestVolumeSnapshotHandoff(r.Context(), volumeID, snapshotID, input)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	s.writeVolumeSnapshotResult(w, result, err)
}

func (s *Server) handleVolumeSnapshotHandoff(w http.ResponseWriter, r *http.Request, volumeID, snapshotID, handoffID string) {
	if r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	result, err := s.pocketController.CancelVolumeSnapshotHandoff(r.Context(), volumeID, snapshotID, handoffID)
	s.writeVolumeSnapshotResult(w, result, err)
}

func (s *Server) handleVolumeSnapshotHandoffReceipt(w http.ResponseWriter, r *http.Request, volumeID, snapshotID, handoffID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var receipt PocketVolumeSnapshotHandoffReceipt
	if !decodeBody(w, r, &receipt) {
		return
	}
	result, err := s.pocketController.ConfirmVolumeSnapshotHandoff(r.Context(), volumeID, snapshotID, handoffID, receipt)
	s.writeVolumeSnapshotResult(w, result, err)
}

func (s *Server) handleVolumeSnapshotHandoffAttestations(w http.ResponseWriter, r *http.Request, volumeID, snapshotID, handoffID string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var input PocketVolumeSnapshotHandoffAttestationInput
	if !decodeBody(w, r, &input) {
		return
	}
	result, err := s.pocketController.AttestVolumeSnapshotHandoff(r.Context(), volumeID, snapshotID, handoffID, input)
	s.writeVolumeSnapshotResult(w, result, err)
}

func (s *Server) writeVolumeSnapshotResult(w http.ResponseWriter, result any, err error) {
	if errors.Is(err, ErrPocketVolumeNotFound) || errors.Is(err, ErrPocketVolumeSnapshotNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	if errors.Is(err, ErrPocketVolumeInUse) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, result, http.StatusOK)
}
