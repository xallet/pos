package httpinterface

import (
	"context"
	"io"
	"net/http"
)

type LoadCollectionRequest struct{ Body []byte }

type LoadSource interface {
	ListLoads(context.Context) (InterfaceResponse, error)
	AcceptLoadCommand(context.Context, LoadCollectionRequest) (InterfaceResponse, error)
}

func NewLoadCollectionHandler(source LoadSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Load source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path != "/api/loads" {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			response, err := source.ListLoads(r.Context())
			writeInterfaceResponse(w, r, response, err)
		case http.MethodPost:
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil || len(body) == 0 {
				http.Error(w, "invalid Load command request", http.StatusBadRequest)
				return
			}
			response, err := source.AcceptLoadCommand(r.Context(), LoadCollectionRequest{Body: body})
			writeInterfaceResponse(w, r, response, err)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}
