package httpinterface

import (
	"encoding/json"
	"net/http"
	"strings"
)

// V1CompositionSource is the narrow host projection used by the HTTP
// Interface Package for the active composition endpoint. It deliberately
// returns a public wire model rather than a runtime or kernel record.
type V1CompositionSource interface {
	V1Composition() V1CompositionView
}

type v1ResponseEnvelope struct {
	Data any `json:"data"`
}

type v1InterfaceErrorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// NewV1Handler owns the HTTP-specific dispatch that has been extracted from
// the runtime. Unmigrated V1 routes are delegated to the host's legacy V1
// handler until each route receives its own public facade method.
func NewV1Handler(facade Facade) http.Handler {
	if facade == nil {
		return nil
	}
	fallback := facade.V1Handler()
	if fallback == nil {
		fallback = http.NotFoundHandler()
	}
	composition, _ := facade.(V1CompositionSource)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1"), "/")
		if path == "composition" && composition != nil {
			if r.Method != http.MethodGet {
				writeV1InterfaceError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
				return
			}
			writeV1Response(w, composition.V1Composition(), http.StatusOK)
			return
		}
		fallback.ServeHTTP(w, r)
	})
}

func writeV1Response(w http.ResponseWriter, value any, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v1ResponseEnvelope{Data: value})
}

func writeV1InterfaceError(w http.ResponseWriter, status int, code, message string) {
	payload := v1InterfaceErrorEnvelope{}
	payload.Error.Code, payload.Error.Message = code, message
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
