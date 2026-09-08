package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type LoadVMSnapshotRequest struct {
	ID       string
	Snapshot string
	Body     json.RawMessage
}

type LoadVMSnapshotSource interface {
	ListVMSnapshots(context.Context, string) (InterfaceResponse, error)
	CreateVMSnapshot(context.Context, LoadVMSnapshotRequest) (InterfaceResponse, error)
	RestoreVMSnapshot(context.Context, LoadVMSnapshotRequest) (InterfaceResponse, error)
}

func NewLoadVMSnapshotHandler(source LoadVMSnapshotSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "VM snapshot source unavailable", http.StatusServiceUnavailable)
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/loads/"), "/")
		parts := strings.Split(path, "/")
		if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || parts[1] != "vm-snapshots" {
			http.NotFound(w, r)
			return
		}
		if len(parts) == 2 {
			switch r.Method {
			case http.MethodGet:
				response, err := source.ListVMSnapshots(r.Context(), parts[0])
				writeInterfaceResponse(w, r, response, err)
			case http.MethodPost:
				body, ok := readInterfaceBody(w, r)
				if !ok {
					return
				}
				response, err := source.CreateVMSnapshot(r.Context(), LoadVMSnapshotRequest{ID: parts[0], Body: body})
				writeInterfaceResponse(w, r, response, err)
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			}
			return
		}
		if parts[2] == "" || (r.Method != http.MethodPost && r.Method != http.MethodPut) {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		response, err := source.RestoreVMSnapshot(r.Context(), LoadVMSnapshotRequest{ID: parts[0], Snapshot: parts[2]})
		writeInterfaceResponse(w, r, response, err)
	})
}
