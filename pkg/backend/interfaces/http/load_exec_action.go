package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// LoadExecActionRequest is the typed boundary for executing a command against
// one placed Load. The Interface Package owns HTTP decoding; the kernel source
// owns placement, approval, and execution policy.
type LoadExecActionRequest struct {
	ID   string
	Body json.RawMessage
}

type LoadExecActionSource interface {
	ExecuteLoadAction(context.Context, LoadExecActionRequest) (InterfaceResponse, error)
}

func NewLoadExecActionHandler(source LoadExecActionSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Load execution source unavailable", http.StatusServiceUnavailable)
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/loads/"), "/")
		parts := strings.Split(path, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] != "exec" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, ok := readInterfaceBody(w, r)
		if !ok {
			return
		}
		response, err := source.ExecuteLoadAction(r.Context(), LoadExecActionRequest{ID: parts[0], Body: body})
		writeInterfaceResponse(w, r, response, err)
	})
}
