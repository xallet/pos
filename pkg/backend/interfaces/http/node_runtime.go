package httpinterface

import (
	"context"
	"net/http"
	"strings"
)

type NodeRuntimeSource interface {
	ListNodeLoads(context.Context, string) (InterfaceResponse, error)
	ListNodeRouteLeases(context.Context, string) (InterfaceResponse, error)
}

func NewNodeRuntimeHandler(source NodeRuntimeSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Node runtime source unavailable", http.StatusServiceUnavailable)
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/nodes/"), "/")
		parts := strings.Split(path, "/")
		if len(parts) != 2 || parts[0] == "" || (parts[1] != "loads" && parts[1] != "route-leases") {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var response InterfaceResponse
		var err error
		if parts[1] == "loads" {
			response, err = source.ListNodeLoads(r.Context(), parts[0])
		} else {
			response, err = source.ListNodeRouteLeases(r.Context(), parts[0])
		}
		writeInterfaceResponse(w, r, response, err)
	})
}
