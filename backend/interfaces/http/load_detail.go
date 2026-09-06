package httpinterface

import (
	"context"
	"io"
	"net/http"
	"strings"
)

type LoadDetailRequest struct {
	ID     string
	Action string
	Body   []byte
}

type LoadDetailSource interface {
	GetLoad(context.Context, LoadDetailRequest) (InterfaceResponse, error)
	GetLoadByServiceID(context.Context, LoadDetailRequest) (InterfaceResponse, error)
	ExecuteLoadDetail(context.Context, LoadDetailRequest) (InterfaceResponse, error)
}

func NewLoadDetailHandler(source LoadDetailSource, action string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Load source unavailable", http.StatusServiceUnavailable)
			return
		}
		id := r.PathValue("loadID")
		if id == "" {
			path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/loads/"), "/")
			if action == "get-by-service" {
				path = strings.Trim(strings.TrimPrefix(path, "by-service-id/"), "/")
			}
			id = strings.Split(path, "/")[0]
		}
		if action == "get-by-service" {
			if r.Method != http.MethodGet || id == "" || strings.Contains(id, "/") {
				http.NotFound(w, r)
				return
			}
			response, err := source.GetLoadByServiceID(r.Context(), LoadDetailRequest{ID: id, Action: action})
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		request := LoadDetailRequest{ID: id, Action: action}
		if action == "get" {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err := source.GetLoad(r.Context(), request)
			writeInterfaceResponse(w, r, response, err)
			return
		}
		if action == "start" || action == "stop" || action == "restart" {
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
		} else if action == "status" {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
		} else {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost {
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil {
				http.Error(w, "invalid Load request", http.StatusBadRequest)
				return
			}
			request.Body = body
		}
		response, err := source.ExecuteLoadDetail(r.Context(), request)
		writeInterfaceResponse(w, r, response, err)
	})
}
