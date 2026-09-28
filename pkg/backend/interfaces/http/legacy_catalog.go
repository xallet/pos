package httpinterface

import (
	"encoding/json"
	"net/http"
	"strings"
)

// LegacyCatalogSource is the narrow read-only facade for the old host and
// catalog inspection endpoints. Catalog construction stays in the kernel;
// this Interface Package owns their HTTP representation.
type LegacyCatalogSource interface {
	LegacyHosts() (json.RawMessage, error)
	LegacyCatalog(host string) (json.RawMessage, error)
}

func NewLegacyHostsHandler(source LegacyCatalogSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "catalog source unavailable", http.StatusServiceUnavailable)
			return
		}
		value, err := source.LegacyHosts()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, value, http.StatusOK)
	})
}

func NewLegacyCatalogHandler(source LegacyCatalogSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "catalog source unavailable", http.StatusServiceUnavailable)
			return
		}
		value, err := source.LegacyCatalog(strings.TrimSpace(r.URL.Query().Get("host")))
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, value, http.StatusOK)
	})
}
