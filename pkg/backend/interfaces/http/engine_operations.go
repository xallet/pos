package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type EngineOperationRequest struct {
	EngineID  string
	Operation string
	Method    string
	Since     string
	Until     string
	Body      json.RawMessage
}

type EngineOperationSource interface {
	ExecuteEngineOperation(context.Context, EngineOperationRequest) (InterfaceResponse, error)
}

func NewEngineOperationHandler(source EngineOperationSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "engine operation source unavailable", http.StatusServiceUnavailable)
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/engines/"), "/")
		parts := strings.Split(path, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body := json.RawMessage(nil)
		if r.Method == http.MethodPost {
			var ok bool
			body, ok = readInterfaceBody(w, r)
			if !ok {
				return
			}
		}
		response, err := source.ExecuteEngineOperation(r.Context(), EngineOperationRequest{
			EngineID: parts[0], Operation: parts[1], Method: r.Method,
			Since: r.URL.Query().Get("since"), Until: r.URL.Query().Get("until"), Body: body,
		})
		writeInterfaceResponse(w, r, response, err)
	})
}
