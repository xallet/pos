package httpinterface

import (
	"context"
	"io"
	"net/http"
)

type LoadExecRequest struct{ Body []byte }

type LoadExecSource interface {
	ExecuteLoad(context.Context, LoadExecRequest) (InterfaceResponse, error)
}

func NewLoadExecHandler(source LoadExecSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/loads/exec" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "Load execution source unavailable", http.StatusServiceUnavailable)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil || len(body) == 0 {
			http.Error(w, "invalid Load execution request", http.StatusBadRequest)
			return
		}
		response, err := source.ExecuteLoad(r.Context(), LoadExecRequest{Body: body})
		writeInterfaceResponse(w, r, response, err)
	})
}
