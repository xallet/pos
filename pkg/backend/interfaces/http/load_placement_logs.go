package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type LoadPlacementLogsRequest struct {
	ID   string
	Body json.RawMessage
}

type LoadPlacementLogsSource interface {
	GetLoadPlacementLogs(context.Context, LoadPlacementLogsRequest) (InterfaceResponse, error)
}

func NewLoadPlacementLogsHandler(source LoadPlacementLogsSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Load placement log source unavailable", http.StatusServiceUnavailable)
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/loads/"), "/")
		parts := strings.Split(path, "/")
		if len(parts) != 3 || parts[0] == "" || parts[1] != "placement" || parts[2] != "logs" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, ok := readInterfaceBody(w, r)
		if !ok {
			return
		}
		response, err := source.GetLoadPlacementLogs(r.Context(), LoadPlacementLogsRequest{ID: parts[0], Body: body})
		writeInterfaceResponse(w, r, response, err)
	})
}
