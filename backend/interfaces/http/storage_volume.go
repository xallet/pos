package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type VolumeOperationRequest struct {
	Action     string
	VolumeID   string
	SnapshotID string
	HandoffID  string
	Body       json.RawMessage
}

type VolumeSource interface {
	ListVolumes(context.Context, string) (InterfaceResponse, error)
	ExecuteVolume(context.Context, VolumeOperationRequest) (InterfaceResponse, error)
}

func NewVolumeHandler(source VolumeSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "volume source unavailable", http.StatusServiceUnavailable)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/volumes")
		if path == "" || path == "/" {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err := source.ListVolumes(r.Context(), r.URL.Query().Get("applicationId"))
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if !strings.HasPrefix(path, "/") {
			http.NotFound(w, r)
			return
		}
		parts := strings.Split(strings.Trim(path, "/"), "/")
		if len(parts) == 0 || parts[0] == "" {
			http.NotFound(w, r)
			return
		}
		request := VolumeOperationRequest{VolumeID: parts[0]}
		switch {
		case len(parts) == 1:
			if r.Method == http.MethodGet {
				request.Action = "get"
			} else if r.Method == http.MethodDelete {
				request.Action = "delete"
			} else {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
		case len(parts) == 2 && parts[1] == "snapshots":
			if r.Method == http.MethodGet {
				request.Action = "list-snapshots"
			} else if r.Method == http.MethodPost {
				request.Action = "create-snapshot"
			} else {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
		case len(parts) == 3 && parts[1] == "snapshots" && parts[2] == "import" && r.Method == http.MethodPost:
			request.Action = "import-snapshot"
		case len(parts) == 4 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "restore" && r.Method == http.MethodPost:
			request.Action, request.SnapshotID = "restore-snapshot", parts[2]
		case len(parts) == 4 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoff-attestations" && r.Method == http.MethodPost:
			request.Action, request.SnapshotID = "submit-handoff-attestation", parts[2]
		case len(parts) == 4 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs":
			request.SnapshotID = parts[2]
			if r.Method == http.MethodGet {
				request.Action = "list-handoffs"
			} else if r.Method == http.MethodPost {
				request.Action = "request-handoff"
			} else {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
		case len(parts) == 5 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" && r.Method == http.MethodDelete:
			request.Action, request.SnapshotID, request.HandoffID = "cancel-handoff", parts[2], parts[4]
		case len(parts) == 6 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" && parts[5] == "receipt" && r.Method == http.MethodPost:
			request.Action, request.SnapshotID, request.HandoffID = "confirm-handoff", parts[2], parts[4]
		case len(parts) == 6 && parts[1] == "snapshots" && parts[2] != "" && parts[3] == "handoffs" && parts[4] != "" && parts[5] == "attestations" && r.Method == http.MethodPost:
			request.Action, request.SnapshotID, request.HandoffID = "attest-handoff", parts[2], parts[4]
		default:
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost && request.Action != "create-snapshot" && request.Action != "restore-snapshot" {
			var ok bool
			request.Body, ok = readInterfaceBody(w, r)
			if !ok {
				return
			}
		}
		response, err := source.ExecuteVolume(r.Context(), request)
		writeInterfaceResponse(w, r, response, err)
	})
}

// NewVolumeHandoffTransportHandler exposes only the signed receiver receipt
// and target attestation callbacks used by the storage peer protocol. It is a
// transport boundary, not a public volume-management collection.
func NewVolumeHandoffTransportHandler(prefix string, source VolumeSource) http.Handler {
	prefix = strings.TrimRight(prefix, "/")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "volume source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, prefix+"/")
		if path == r.URL.Path || path == "" {
			http.NotFound(w, r)
			return
		}
		parts := strings.Split(strings.Trim(path, "/"), "/")
		if len(parts) != 6 || parts[0] == "" || parts[1] != "snapshots" || parts[2] == "" || parts[3] != "handoffs" || parts[4] == "" {
			http.NotFound(w, r)
			return
		}
		request := VolumeOperationRequest{VolumeID: parts[0], SnapshotID: parts[2], HandoffID: parts[4]}
		switch parts[5] {
		case "receipt":
			request.Action = "confirm-handoff"
		case "attestations":
			request.Action = "attest-handoff"
		default:
			http.NotFound(w, r)
			return
		}
		var ok bool
		request.Body, ok = readInterfaceBody(w, r)
		if !ok {
			return
		}
		response, err := source.ExecuteVolume(r.Context(), request)
		writeInterfaceResponse(w, r, response, err)
	})
}
