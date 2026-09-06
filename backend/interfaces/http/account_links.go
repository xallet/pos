package httpinterface

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// AccountSource is the legacy account-link facade. Provider account behavior
// and durable binding state remain behind this contract; this Interface
// Package owns the URL structure and request/response rules.
type AccountSource interface {
	ListAccountLinks(context.Context) (InterfaceResponse, error)
	CreateAccountLink(context.Context, json.RawMessage) (InterfaceResponse, error)
	PatchAccountLink(context.Context, string, json.RawMessage) (InterfaceResponse, error)
	ListAccountBindings(context.Context, string) (InterfaceResponse, error)
	CreateAccountBinding(context.Context, string, json.RawMessage) (InterfaceResponse, error)
	PatchAccountBinding(context.Context, string, string, json.RawMessage) (InterfaceResponse, error)
}

func NewAccountLinksHandler(source AccountSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "account source unavailable", http.StatusServiceUnavailable)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/account-links")
		if path != "" && path != "/" && !strings.HasPrefix(path, "/") {
			http.NotFound(w, r)
			return
		}
		if path == "" || path == "/" {
			switch r.Method {
			case http.MethodGet:
				response, err := source.ListAccountLinks(r.Context())
				writeAccountResponse(w, response, err)
			case http.MethodPost:
				body, ok := readInterfaceBody(w, r)
				if !ok {
					return
				}
				response, err := source.CreateAccountLink(r.Context(), body)
				writeAccountResponse(w, response, err)
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			}
			return
		}

		parts := strings.Split(strings.Trim(path, "/"), "/")
		if len(parts) == 2 && parts[0] != "" && parts[1] == "bindings" {
			accountID := parts[0]
			switch r.Method {
			case http.MethodGet:
				response, err := source.ListAccountBindings(r.Context(), accountID)
				writeAccountResponse(w, response, err)
			case http.MethodPost:
				body, ok := readInterfaceBody(w, r)
				if !ok {
					return
				}
				response, err := source.CreateAccountBinding(r.Context(), accountID, body)
				writeAccountResponse(w, response, err)
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			}
			return
		}
		if len(parts) == 3 && parts[0] != "" && parts[1] == "bindings" && parts[2] != "" {
			if r.Method != http.MethodPatch {
				http.NotFound(w, r)
				return
			}
			body, ok := readInterfaceBody(w, r)
			if !ok {
				return
			}
			response, err := source.PatchAccountBinding(r.Context(), parts[0], parts[2], body)
			writeAccountResponse(w, response, err)
			return
		}
		if len(parts) == 1 && parts[0] != "" {
			if r.Method != http.MethodPatch {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			body, ok := readInterfaceBody(w, r)
			if !ok {
				return
			}
			response, err := source.PatchAccountLink(r.Context(), parts[0], body)
			writeAccountResponse(w, response, err)
			return
		}
		http.NotFound(w, r)
	})
}

func writeAccountResponse(w http.ResponseWriter, response InterfaceResponse, sourceErr error) {
	if sourceErr != nil {
		http.Error(w, sourceErr.Error(), http.StatusServiceUnavailable)
		return
	}
	status := response.Status
	if status == 0 {
		status = http.StatusOK
	}
	writeRawJSON(w, response.Payload, status)
}

func readInterfaceBody(w http.ResponseWriter, r *http.Request) (json.RawMessage, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if err != nil || len(body) > 1<<20 || !json.Valid(body) || len(body) == 0 || string(body) == "null" {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return nil, false
	}
	return body, true
}
