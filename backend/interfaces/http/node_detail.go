package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

type NodeDetailRequest struct {
	ID   string
	Body json.RawMessage
}

type NodeDetailSource interface {
	GetNode(context.Context, string) (InterfaceResponse, error)
	UpsertNode(context.Context, NodeDetailRequest) (InterfaceResponse, error)
}

func NewNodeDetailHandler(source NodeDetailSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "node source unavailable", http.StatusServiceUnavailable)
			return
		}
		id := r.PathValue("nodeID")
		if id == "" {
			id = strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/nodes/"), "/")
		}
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			response, err := source.GetNode(r.Context(), id)
			writeInterfaceResponse(w, r, response, err)
		case http.MethodPost:
			body, ok := readInterfaceBody(w, r)
			if !ok {
				return
			}
			response, err := source.UpsertNode(r.Context(), NodeDetailRequest{ID: id, Body: body})
			writeInterfaceResponse(w, r, response, err)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}
