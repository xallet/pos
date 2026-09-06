package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type QuarantineSource interface {
	ListQuarantine(context.Context) (InterfaceResponse, error)
	LinkQuarantined(context.Context, string, json.RawMessage) (InterfaceResponse, error)
}

func NewQuarantineHandler(source QuarantineSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/quarantine")
		if path != "" && path != "/" && !strings.HasPrefix(path, "/") {
			http.NotFound(w, r)
			return
		}
		if source == nil {
			http.Error(w, "quarantine source unavailable", http.StatusServiceUnavailable)
			return
		}
		path = strings.Trim(path, "/")
		if path == "" {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err := source.ListQuarantine(r.Context())
			writeInterfaceResponse(w, r, response, err)
			return
		}
		parts := strings.Split(path, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] != "link" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		body, ok := readInterfaceBody(w, r)
		if !ok {
			return
		}
		response, err := source.LinkQuarantined(r.Context(), parts[0], body)
		writeInterfaceResponse(w, r, response, err)
	})
}
