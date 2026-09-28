package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type WorkerHandoffSource interface {
	AcceptWorkerHandoff(context.Context, json.RawMessage) (InterfaceResponse, error)
	ActivateWorkerHandoff(context.Context, string, json.RawMessage) (InterfaceResponse, error)
	CancelWorkerHandoff(context.Context, string, json.RawMessage) (InterfaceResponse, error)
}

func NewWorkerHandoffHandler(source WorkerHandoffSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Worker handoff source unavailable", http.StatusServiceUnavailable)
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
		var response InterfaceResponse
		var err error
		switch {
		case r.URL.Path == "/api/worker-handoffs":
			response, err = source.AcceptWorkerHandoff(r.Context(), body)
		case strings.HasPrefix(r.URL.Path, "/api/worker-handoffs/"):
			parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/worker-handoffs/"), "/"), "/")
			if len(parts) != 2 || parts[0] == "" || (parts[1] != "activate" && parts[1] != "cancel") {
				http.NotFound(w, r)
				return
			}
			if parts[1] == "activate" {
				response, err = source.ActivateWorkerHandoff(r.Context(), parts[0], body)
			} else {
				response, err = source.CancelWorkerHandoff(r.Context(), parts[0], body)
			}
		default:
			http.NotFound(w, r)
			return
		}
		writeInterfaceResponse(w, r, response, err)
	})
}
