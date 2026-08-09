package runtime

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// DiskCreateRequest is the body for creating a managed disk.
type DiskCreateRequest struct {
	Name      string        `json:"name"`
	Size      string        `json:"size"`
	Placement DiskPlacement `json:"placement"`
}

type diskSnapshotRequest struct {
	Name      string `json:"name"`
	Retention int    `json:"retention"`
}

type diskAttachRequest struct {
	WorkloadID string `json:"workloadId"`
	Target     string `json:"target,omitempty"`
}

type diskResizeRequest struct {
	Size string `json:"size"`
}

type driveMountRequest struct {
	GrantID string `json:"grantId,omitempty"`
}

func (s *Server) handleDisks(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/disks" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{"disks": s.supervisor.ListDiskViews()}, http.StatusOK)
	case http.MethodPost:
		var body DiskCreateRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid disk request: "+err.Error(), http.StatusBadRequest)
			return
		}
		disk, err := s.supervisor.CreateDisk(r.Context(), body.Name, body.Size, body.Placement)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, ErrDiskUnsupported) {
				status = http.StatusUnprocessableEntity
			} else if errors.Is(err, ErrDiskInUse) {
				status = http.StatusConflict
			}
			http.Error(w, err.Error(), status)
			return
		}
		writeJSON(w, map[string]any{"disk": disk}, http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDisk(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/disks/"), "/")
	parts := strings.Split(path, "/")
	id := parts[0]
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if len(parts) > 1 && parts[1] == "snapshots" {
		s.handleDiskSnapshots(w, r, id, parts[2:])
		return
	}
	if len(parts) > 1 && parts[1] == "attach" {
		s.handleDiskAttach(w, r, id)
		return
	}
	if len(parts) > 1 && parts[1] == "detach" {
		s.handleDiskDetach(w, r, id)
		return
	}
	if len(parts) > 1 && parts[1] == "resize" {
		s.handleDiskResize(w, r, id)
		return
	}
	if len(parts) > 1 && parts[1] == "mount" {
		s.handleDriveMount(w, r, id)
		return
	}
	if len(parts) > 1 && parts[1] == "unmount" {
		s.handleDriveUnmount(w, r, id)
		return
	}
	switch r.Method {
	case http.MethodGet:
		disk, err := s.supervisor.GetDiskView(id)
		if err != nil {
			s.diskError(w, err)
			return
		}
		writeJSON(w, map[string]any{"disk": disk}, http.StatusOK)
	case http.MethodDelete:
		if err := s.supervisor.DeleteDisk(r.Context(), id); err != nil {
			s.diskError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDiskSnapshots(w http.ResponseWriter, r *http.Request, id string, rest []string) {
	ctx := r.Context()
	if len(rest) > 0 && rest[0] != "" {
		// POST /api/disks/{id}/snapshots/{name} -> restore
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := s.supervisor.RestoreDiskSnapshot(ctx, id, rest[0]); err != nil {
			s.diskError(w, err)
			return
		}
		writeJSON(w, map[string]any{"restored": rest[0]}, http.StatusOK)
		return
	}
	switch r.Method {
	case http.MethodGet:
		snapshots, err := s.supervisor.ListDiskSnapshots(ctx, id)
		if err != nil {
			s.diskError(w, err)
			return
		}
		writeJSON(w, map[string]any{"snapshots": snapshots}, http.StatusOK)
	case http.MethodPost:
		var body diskSnapshotRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid snapshot request: "+err.Error(), http.StatusBadRequest)
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			http.Error(w, "snapshot name is required", http.StatusBadRequest)
			return
		}
		if err := s.supervisor.CreateDiskSnapshot(ctx, id, body.Name, body.Retention); err != nil {
			s.diskError(w, err)
			return
		}
		writeJSON(w, map[string]any{"snapshot": body.Name}, http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleDiskAttach(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body diskAttachRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid attach request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.WorkloadID) == "" {
		http.Error(w, "workloadId is required", http.StatusBadRequest)
		return
	}
	if err := s.supervisor.AttachDisk(r.Context(), id, body.WorkloadID, body.Target); err != nil {
		s.diskError(w, err)
		return
	}
	disk, err := s.supervisor.GetDisk(id)
	if err != nil {
		s.diskError(w, err)
		return
	}
	writeJSON(w, map[string]any{"disk": disk}, http.StatusOK)
}

func (s *Server) handleDiskDetach(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body diskAttachRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid detach request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.supervisor.DetachDisk(r.Context(), id, body.WorkloadID); err != nil {
		s.diskError(w, err)
		return
	}
	disk, err := s.supervisor.GetDisk(id)
	if err != nil {
		s.diskError(w, err)
		return
	}
	writeJSON(w, map[string]any{"disk": disk}, http.StatusOK)
}

func (s *Server) handleDiskResize(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body diskResizeRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid resize request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.supervisor.ResizeDisk(r.Context(), id, body.Size); err != nil {
		s.diskError(w, err)
		return
	}
	writeJSON(w, map[string]any{"resized": body.Size}, http.StatusOK)
}

func (s *Server) handleDriveMount(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body driveMountRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid mount request: "+err.Error(), http.StatusBadRequest)
		return
	}
	mount, err := s.supervisor.MountDriveDisk(r.Context(), id, body.GrantID)
	if err != nil {
		s.driveMountError(w, err)
		return
	}
	writeJSON(w, map[string]any{"driveMount": mount}, http.StatusOK)
}

func (s *Server) handleDriveUnmount(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	mount, err := s.supervisor.UnmountDriveDisk(r.Context(), id)
	if err != nil {
		s.driveMountError(w, err)
		return
	}
	writeJSON(w, map[string]any{"driveMount": mount}, http.StatusOK)
}

func (s *Server) driveMountError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrDriveMountNotFound), errors.Is(err, ErrDriveNotMounted):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, ErrDriveMountActive):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, ErrDriveMountUnsupported), errors.Is(err, ErrDiskUnsupported):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) diskError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrDiskNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, ErrDiskInUse):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, ErrDiskUnsupported):
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
