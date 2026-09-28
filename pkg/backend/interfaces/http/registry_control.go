package httpinterface

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

// RegistryControlResponse is the serialized result of a registry control
// operation. The kernel source chooses the public status and payload; this
// Interface Package owns transport dispatch and request limits.
type RegistryControlResponse struct {
	Payload json.RawMessage
	Status  int
}

// RegistryControlSource is the narrow facade for registry Composition and
// observation-grant operations. It contains no HTTP server or database types.
type RegistryControlSource interface {
	RegistryComposition(context.Context, string, json.RawMessage) (RegistryControlResponse, error)
	RegistryObservationGrants(context.Context, string, json.RawMessage) (RegistryControlResponse, error)
}

func NewRegistryControlHandler(source RegistryControlSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var operation func(context.Context, string, json.RawMessage) (RegistryControlResponse, error)
		switch r.URL.Path {
		case "/api/registry/composition":
			if r.Method != http.MethodGet && r.Method != http.MethodPut {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if source != nil {
				operation = source.RegistryComposition
			}
		case "/api/registry/observation-grants":
			if r.Method != http.MethodGet && r.Method != http.MethodPut {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if source != nil {
				operation = source.RegistryObservationGrants
			}
		default:
			http.NotFound(w, r)
			return
		}
		if operation == nil {
			http.Error(w, "registry control source unavailable", http.StatusServiceUnavailable)
			return
		}
		body := json.RawMessage(nil)
		if r.Method == http.MethodPut {
			value, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil {
				http.Error(w, "invalid registry control request", http.StatusBadRequest)
				return
			}
			body = json.RawMessage(value)
		}
		result, err := operation(r.Context(), r.Method, body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if result.Status == 0 {
			result.Status = http.StatusOK
		}
		writeRawJSON(w, result.Payload, result.Status)
	})
}
