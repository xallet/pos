package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type LoadDesiredRequest struct {
	ID   string
	Body []byte
}

type LoadRuntimeSource interface {
	GetLoadLogs(context.Context, string) (InterfaceResponse, error)
	SetLoadDesired(context.Context, LoadDesiredRequest) (InterfaceResponse, error)
}

// LoadRemoteLogsSource is the signed peer callback used by a remote Computer
// to read logs. It is optional so the runtime handler can still be mounted
// with a read/desired-state source alone.
type LoadRemoteLogsSource interface {
	AcceptRemoteLoadLogs(context.Context, json.RawMessage) (InterfaceResponse, error)
}

// NewLoadRuntimeHandler owns the stable logs and desired-state paths. A
// fallback keeps host-specific operations reachable for transitional mounts.
func NewLoadRuntimeHandler(source LoadRuntimeSource, fallback http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Load runtime source unavailable", http.StatusServiceUnavailable)
			return
		}
		id := r.PathValue("loadID")
		if id == "" {
			path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/loads/"), "/")
			parts := strings.Split(path, "/")
			if len(parts) == 2 {
				id = parts[0]
			}
		}
		if id == "" || strings.Contains(id, "/") {
			if fallback != nil {
				fallback.ServeHTTP(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.Query().Get("source") == "remote" {
			remote, ok := source.(LoadRemoteLogsSource)
			if !ok {
				if fallback != nil {
					fallback.ServeHTTP(w, r)
					return
				}
				http.NotFound(w, r)
				return
			}
			body, valid := readInterfaceBody(w, r)
			if !valid {
				return
			}
			response, err := remote.AcceptRemoteLoadLogs(r.Context(), body)
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if strings.HasSuffix(strings.Trim(r.URL.Path, "/"), "/logs") && r.Method == http.MethodGet {
			response, err := source.GetLoadLogs(r.Context(), id)
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if strings.HasSuffix(strings.Trim(r.URL.Path, "/"), "/desired") && r.Method == http.MethodPut {
			body, ok := readInterfaceBody(w, r)
			if !ok {
				return
			}
			response, err := source.SetLoadDesired(r.Context(), LoadDesiredRequest{ID: id, Body: body})
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if fallback != nil {
			fallback.ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
	})
}
