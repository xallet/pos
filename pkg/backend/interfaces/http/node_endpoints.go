package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type NodeEndpointSource interface {
	ListNodeEndpoints(context.Context, string) (InterfaceResponse, error)
	CreateNodeEndpoint(context.Context, string, json.RawMessage) (InterfaceResponse, error)
	PatchNodeEndpoint(context.Context, string, string, json.RawMessage) (InterfaceResponse, error)
}

func NewNodeEndpointsHandler(source NodeEndpointSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/api/nodes/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/"), "/")
		if len(parts) < 2 || parts[0] == "" || parts[1] != "endpoints" {
			http.NotFound(w, r)
			return
		}
		if source == nil {
			http.Error(w, "node endpoint source unavailable", http.StatusServiceUnavailable)
			return
		}
		nodeID := parts[0]
		if len(parts) == 2 {
			switch r.Method {
			case http.MethodGet:
				response, err := source.ListNodeEndpoints(r.Context(), nodeID)
				writeInterfaceResponse(w, r, response, err)
			case http.MethodPost:
				body, ok := readInterfaceBody(w, r)
				if !ok {
					return
				}
				response, err := source.CreateNodeEndpoint(r.Context(), nodeID, body)
				writeInterfaceResponse(w, r, response, err)
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			}
			return
		}
		if len(parts) != 3 || parts[2] == "" || r.Method != http.MethodPatch {
			http.NotFound(w, r)
			return
		}
		body, ok := readInterfaceBody(w, r)
		if !ok {
			return
		}
		response, err := source.PatchNodeEndpoint(r.Context(), nodeID, parts[2], body)
		writeInterfaceResponse(w, r, response, err)
	})
}
