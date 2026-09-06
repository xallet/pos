package httpinterface

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
)

// EntitySource is the legacy Entity facade. Ownership semantics and durable
// state remain in the kernel; this Interface Package owns the endpoint.
type EntitySource interface {
	GetEntity(context.Context) (InterfaceResponse, error)
	PutEntity(context.Context, json.RawMessage) (InterfaceResponse, error)
}

// InterfaceResponse carries a source-produced JSON response and status while
// keeping runtime implementation types out of the Interface Package.
type InterfaceResponse struct {
	Payload     json.RawMessage
	Status      int
	ContentType string
	Headers     map[string]string
}

func NewEntityHandler(source EntitySource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/entity" {
			http.NotFound(w, r)
			return
		}
		if source == nil {
			http.Error(w, "entity source unavailable", http.StatusServiceUnavailable)
			return
		}
		switch r.Method {
		case http.MethodGet:
			response, err := source.GetEntity(r.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			status := response.Status
			if status == 0 {
				status = http.StatusOK
			}
			writeRawJSON(w, response.Payload, status)
		case http.MethodPut:
			body, err := readEntityRequestBody(w, r)
			if err != nil {
				http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
				return
			}
			response, err := source.PutEntity(r.Context(), body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			status := response.Status
			if status == 0 {
				status = http.StatusOK
			}
			writeRawJSON(w, response.Payload, status)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

func readEntityRequestBody(w http.ResponseWriter, r *http.Request) (json.RawMessage, error) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	var body json.RawMessage
	if err := decoder.Decode(&body); err != nil {
		return nil, err
	}
	if len(body) == 0 || string(body) == "null" {
		return nil, io.ErrUnexpectedEOF
	}
	return body, nil
}
