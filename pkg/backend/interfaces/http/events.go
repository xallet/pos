package httpinterface

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// EventSource is the narrow event-feed facade exposed by the kernel runtime.
// The Interface Package owns the legacy paths, method rules, and JSON
// representation; event persistence and routing remain behind this contract.
type EventSource interface {
	ListEvents(context.Context, int) (json.RawMessage, error)
	IngestEvent(context.Context, string, json.RawMessage) (EventResponse, error)
	CanonicalEvents(context.Context, string, int) (EventResponse, error)
}

// EventResponse lets the source return a domain-validated response without
// making the HTTP Package depend on runtime or kernel implementation types.
type EventResponse struct {
	Payload json.RawMessage
	Status  int
}

// NewEventHandler owns both the general event endpoint and the adapter-scoped
// ingress endpoint. They share one source so selecting this Interface Package
// does not require selecting any provider implementation.
func NewEventHandler(source EventSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		adapterID, isEventPath := eventPathAdapterID(r.URL.Path)
		canonicalID, isCanonicalPath := canonicalEventPathID(r.URL.Path)
		if !isEventPath && !isCanonicalPath {
			http.NotFound(w, r)
			return
		}
		if source == nil {
			http.Error(w, "event source unavailable", http.StatusServiceUnavailable)
			return
		}

		switch {
		case isCanonicalPath:
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			limit := 0
			if raw := r.URL.Query().Get("limit"); raw != "" {
				parsed, err := strconv.Atoi(raw)
				if err != nil || parsed < 0 {
					http.Error(w, "invalid limit", http.StatusBadRequest)
					return
				}
				limit = parsed
			}
			response, err := source.CanonicalEvents(r.Context(), canonicalID, limit)
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			status := response.Status
			if status == 0 {
				status = http.StatusOK
			}
			writeRawJSON(w, response.Payload, status)
		case adapterID == "" && r.Method == http.MethodGet:
			limit := 100
			if raw := r.URL.Query().Get("limit"); raw != "" {
				parsed, err := strconv.Atoi(raw)
				if err != nil || parsed < 0 {
					http.Error(w, "invalid limit", http.StatusBadRequest)
					return
				}
				limit = parsed
			}
			payload, err := source.ListEvents(r.Context(), limit)
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			writeRawJSON(w, payload, http.StatusOK)
		case r.Method == http.MethodPost:
			body, err := readEventRequestBody(r)
			if err != nil {
				http.Error(w, "invalid event payload", http.StatusBadRequest)
				return
			}
			response, err := source.IngestEvent(r.Context(), adapterID, body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			status := response.Status
			if status == 0 {
				status = http.StatusCreated
			}
			writeRawJSON(w, response.Payload, status)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

func canonicalEventPathID(path string) (string, bool) {
	const prefix = "/api/canonical-events"
	if path == prefix {
		return "", true
	}
	if !strings.HasPrefix(path, prefix+"/") {
		return "", false
	}
	id := strings.Trim(strings.TrimPrefix(path, prefix), "/")
	if id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

func eventPathAdapterID(path string) (string, bool) {
	if path == "/api/events" {
		return "", true
	}
	const prefix = "/api/adapters/"
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || parts[1] != "events" {
		return "", false
	}
	return parts[0], true
}

func readEventRequestBody(r *http.Request) (json.RawMessage, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if err != nil {
		return nil, err
	}
	if len(body) > 1<<20 {
		return nil, errors.New("event payload too large")
	}
	if !json.Valid(body) {
		return nil, errors.New("invalid event payload")
	}
	if len(body) == 0 || string(body) == "null" {
		return nil, errors.New("empty event payload")
	}
	return body, nil
}
