package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// RegistryPluginSource is the narrow lifecycle facade for registry Package
// inspection. The Interface Package owns paths, methods, and JSON responses;
// the kernel source owns discovery, trust, supervision, and lifecycle state.
type RegistryPluginSource interface {
	RegistryPlugins(context.Context) (json.RawMessage, error)
	RegistryPluginStatus(context.Context, string) (json.RawMessage, bool, error)
	RegistryPluginAction(context.Context, string, string) (json.RawMessage, int, error)
}

func NewRegistryPluginHandler(source RegistryPluginSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/api/registry/plugins"
		if r.URL.Path != prefix && !strings.HasPrefix(r.URL.Path, prefix+"/") {
			http.NotFound(w, r)
			return
		}
		if source == nil {
			http.Error(w, "registry plugin source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == prefix {
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			payload, err := source.RegistryPlugins(r.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			writeRawJSON(w, payload, http.StatusOK)
			return
		}

		suffix := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix+"/"), "/")
		parts := strings.Split(suffix, "/")
		if len(parts) < 2 {
			http.NotFound(w, r)
			return
		}
		action := parts[len(parts)-1]
		pluginID := strings.Join(parts[:len(parts)-1], "/")
		if r.Method == http.MethodGet && action == "status" {
			payload, found, err := source.RegistryPluginStatus(r.Context(), pluginID)
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			if !found {
				http.Error(w, "plugin not found", http.StatusNotFound)
				return
			}
			writeRawJSON(w, payload, http.StatusOK)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		switch action {
		case "start", "stop", "restart", "health":
		default:
			http.NotFound(w, r)
			return
		}
		payload, status, err := source.RegistryPluginAction(r.Context(), pluginID, action)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if status == 0 {
			status = http.StatusOK
		}
		writeRawJSON(w, payload, status)
	})
}

func writeRawJSON(w http.ResponseWriter, payload json.RawMessage, status int) {
	w.Header().Set("Content-Type", "application/json")
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}
