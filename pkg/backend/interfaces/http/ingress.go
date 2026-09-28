package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
)

// IngressSource exposes only the normalized ingress configuration operations
// needed by the Interface Package. The kernel retains target selection and
// reverse-proxy execution because those operations are part of the trusted
// data plane, not a provider-facing HTTP presentation concern.
type IngressSource interface {
	ListIngresses(context.Context) (InterfaceResponse, error)
	CreateIngress(context.Context, json.RawMessage) (InterfaceResponse, error)
}

func NewIngressHandler(source IngressSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/ingress" {
			http.NotFound(w, r)
			return
		}
		if source == nil {
			http.Error(w, "ingress source unavailable", http.StatusServiceUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet:
			response, err := source.ListIngresses(r.Context())
			writeInterfaceResponse(w, r, response, err)
		case http.MethodPost:
			body, ok := readInterfaceBody(w, r)
			if !ok {
				return
			}
			response, err := source.CreateIngress(r.Context(), body)
			writeInterfaceResponse(w, r, response, err)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}
