package httpinterface

import (
	"context"
	"io"
	"net/http"
	"strings"
)

type PocketDetailRequest struct {
	ID          string
	ContentType string
	Body        []byte
}

type PocketDetailSource interface {
	GetPocket(context.Context, string) (InterfaceResponse, error)
	UpdatePocket(context.Context, PocketDetailRequest) (InterfaceResponse, error)
}

func NewPocketDetailHandler(source PocketDetailSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Pocket source unavailable", http.StatusServiceUnavailable)
			return
		}
		id := r.PathValue("pocketID")
		if id == "" {
			id = strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/pockets/"), "/")
		}
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			response, err := source.GetPocket(r.Context(), id)
			writeInterfaceResponse(w, r, response, err)
		case http.MethodPut:
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil || len(body) == 0 {
				http.Error(w, "invalid Pocket request", http.StatusBadRequest)
				return
			}
			response, err := source.UpdatePocket(r.Context(), PocketDetailRequest{
				ID: id, ContentType: strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]), Body: body,
			})
			writeInterfaceResponse(w, r, response, err)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}
