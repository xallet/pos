package httpinterface

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func writeJSON(w http.ResponseWriter, payload any, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// RuntimeProviderView is the public projection of one execution provider on
// one Computer. The kernel supplies this data through RuntimeProviderSource;
// this Interface Package owns HTTP filtering and representation.
type RuntimeProviderView struct {
	Schema       string    `json:"schema"`
	NodeID       string    `json:"nodeId"`
	EntityID     string    `json:"entityId"`
	ProviderID   string    `json:"providerId"`
	Health       string    `json:"health,omitempty"`
	Available    bool      `json:"available"`
	Version      string    `json:"version,omitempty"`
	Platform     string    `json:"platform,omitempty"`
	Interfaces   []string  `json:"interfaces,omitempty"`
	Capabilities []string  `json:"capabilities"`
	Limitations  []string  `json:"limitations,omitempty"`
	Error        string    `json:"error,omitempty"`
	ObservedAt   time.Time `json:"observedAt"`
}

// RuntimeProviderSource is the narrow kernel facade needed by the legacy
// runtime-provider Interface Package. It contains no Store, Server, or
// provider implementation.
type RuntimeProviderSource interface {
	RuntimeProviders() ([]RuntimeProviderView, error)
}

func NewRuntimeProviderHandler(source RuntimeProviderSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "runtime provider source unavailable", http.StatusServiceUnavailable)
			return
		}
		providers, err := source.RuntimeProviders()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		query := r.URL.Query()
		nodeID := strings.TrimSpace(query.Get("nodeId"))
		providerID := strings.TrimSpace(query.Get("providerId"))
		health := strings.TrimSpace(query.Get("health"))
		interfaceName := strings.TrimSpace(query.Get("interface"))
		filtered := make([]RuntimeProviderView, 0, len(providers))
		for _, provider := range providers {
			if nodeID != "" && provider.NodeID != nodeID {
				continue
			}
			if providerID != "" && provider.ProviderID != providerID {
				continue
			}
			if health != "" && provider.Health != health {
				continue
			}
			if interfaceName != "" && !containsRuntimeProviderInterface(provider.Interfaces, interfaceName) {
				continue
			}
			filtered = append(filtered, provider)
		}
		writeJSON(w, map[string]any{
			"schema": "xallet.runtime.providers.v1", "providers": filtered,
			"count": len(filtered), "observedAt": time.Now().UTC(),
			"links": map[string]string{"self": r.URL.RequestURI(), "inventories": "/api/inventories"},
		}, http.StatusOK)
	})
}

func containsRuntimeProviderInterface(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
