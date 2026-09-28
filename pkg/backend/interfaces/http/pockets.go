package httpinterface

import (
	"context"
	"io"
	"net/http"
	"strings"
)

type PocketCollectionRequest struct {
	ContentType string
	Body        []byte
}

type PocketSource interface {
	ListPockets(context.Context, string) (InterfaceResponse, error)
	CreatePocket(context.Context, PocketCollectionRequest) (InterfaceResponse, error)
}

func NewPocketCollectionHandler(source PocketSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Pocket source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path != "/api/pockets" {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			response, err := source.ListPockets(r.Context(), strings.TrimSpace(r.URL.Query().Get("serviceId")))
			writeInterfaceResponse(w, r, response, err)
		case http.MethodPost:
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil || len(body) == 0 {
				http.Error(w, "invalid Pocket request", http.StatusBadRequest)
				return
			}
			response, err := source.CreatePocket(r.Context(), PocketCollectionRequest{
				ContentType: strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]), Body: body,
			})
			writeInterfaceResponse(w, r, response, err)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}
