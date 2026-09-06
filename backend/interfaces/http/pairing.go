package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
)

type PairingSource interface {
	CreatePairingToken(context.Context, json.RawMessage) (InterfaceResponse, error)
	ClaimPairing(context.Context, json.RawMessage) (InterfaceResponse, error)
}

func NewPairingHandler(source PairingSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "pairing source unavailable", http.StatusServiceUnavailable)
			return
		}
		var body json.RawMessage
		var ok bool
		if r.Method == http.MethodPost {
			body, ok = readInterfaceBody(w, r)
			if !ok {
				return
			}
		}
		var response InterfaceResponse
		var err error
		switch r.URL.Path {
		case "/api/pairing/tokens":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err = source.CreatePairingToken(r.Context(), body)
		case "/api/pairing/claim":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err = source.ClaimPairing(r.Context(), body)
		default:
			http.NotFound(w, r)
			return
		}
		writeInterfaceResponse(w, r, response, err)
	})
}
