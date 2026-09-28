package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
)

// NodeCollectionSource exposes only the top-level node collection. Nested
// endpoint, guest, and placement routes have separate authorization context
// and are intentionally not inferred by this handler.
type NodeCollectionSource interface {
	ListNodes(context.Context) (InterfaceResponse, error)
	UpsertNode(context.Context, json.RawMessage) (InterfaceResponse, error)
}

func NewNodeCollectionHandler(source NodeCollectionSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/nodes" {
			http.NotFound(w, r)
			return
		}
		if source == nil {
			http.Error(w, "node source unavailable", http.StatusServiceUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet:
			response, err := source.ListNodes(r.Context())
			writeInterfaceResponse(w, r, response, err)
		case http.MethodPost:
			body, ok := readInterfaceBody(w, r)
			if !ok {
				return
			}
			response, err := source.UpsertNode(r.Context(), body)
			writeInterfaceResponse(w, r, response, err)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}
