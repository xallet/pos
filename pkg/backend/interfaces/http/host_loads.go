package httpinterface

import (
	"context"
	"net/http"
	"strings"
)

type HostLoadRequest struct{ ID string }

type HostLoadSource interface {
	ListHostLoads(context.Context) (InterfaceResponse, error)
	GetHostLoad(context.Context, HostLoadRequest) (InterfaceResponse, error)
}

func NewHostLoadHandler(source HostLoadSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "host load source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		suffix := strings.TrimPrefix(r.URL.Path, "/api/host-loads")
		if suffix != "" && suffix != "/" && !strings.HasPrefix(suffix, "/") {
			http.NotFound(w, r)
			return
		}
		id := strings.Trim(strings.TrimPrefix(suffix, "/"), "/")
		if strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		var response InterfaceResponse
		var err error
		if id == "" {
			response, err = source.ListHostLoads(r.Context())
		} else {
			response, err = source.GetHostLoad(r.Context(), HostLoadRequest{ID: id})
		}
		writeInterfaceResponse(w, r, response, err)
	})
}
