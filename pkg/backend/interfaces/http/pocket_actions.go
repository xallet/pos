package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type PocketActionRequest struct {
	ID     string
	Action string
	Body   json.RawMessage
}

type PocketActionSource interface {
	ExecutePocketAction(context.Context, PocketActionRequest) (InterfaceResponse, error)
}

func NewPocketActionHandler(source PocketActionSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Pocket action source unavailable", http.StatusServiceUnavailable)
			return
		}
		id := r.PathValue("pocketID")
		action := r.PathValue("action")
		if id == "" || action == "" {
			parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/pockets/"), "/"), "/")
			if len(parts) == 2 {
				id, action = parts[0], parts[1]
			}
		}
		if id == "" || strings.Contains(id, "/") || !pocketActionName(action) {
			http.NotFound(w, r)
			return
		}
		if (action == "status" || action == "logs") && r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if action == "desired" && r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if (action == "start" || action == "stop" || action == "restart") && r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var body json.RawMessage
		if action == "desired" {
			var ok bool
			body, ok = readInterfaceBody(w, r)
			if !ok {
				return
			}
		} else if r.Method == http.MethodPost {
			body = json.RawMessage(`{}`)
		}
		response, err := source.ExecutePocketAction(r.Context(), PocketActionRequest{ID: id, Action: action, Body: body})
		writeInterfaceResponse(w, r, response, err)
	})
}

func pocketActionName(action string) bool {
	switch action {
	case "status", "logs", "desired", "start", "stop", "restart":
		return true
	default:
		return false
	}
}
