package httpinterface

import (
	"context"
	"net/http"
)

type DiscoverySource interface {
	Discovery(context.Context) (InterfaceResponse, error)
}

func NewDiscoveryHandler(source DiscoverySource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/discovery" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "discovery source unavailable", http.StatusServiceUnavailable)
			return
		}
		response, err := source.Discovery(r.Context())
		writeInterfaceResponse(w, r, response, err)
	})
}
