package runtime

import (
	"net/http"
	"strings"
	"time"
)

// RuntimeProviderView is the client-facing projection of one provider on one
// host. HostRuntimeInventory remains the durable observation envelope; this
// view is optimized for placement UIs and adapter selection.
type RuntimeProviderView struct {
	Schema       string    `json:"schema"`
	NodeID       string    `json:"nodeId"`
	EntityID     string    `json:"entityId"`
	ProviderID   EngineID  `json:"providerId"`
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

func runtimeProviderViews(inventories []HostRuntimeInventory) []RuntimeProviderView {
	values := []RuntimeProviderView{}
	for _, inventory := range inventories {
		for _, provider := range inventory.Engines {
			values = append(values, RuntimeProviderView{
				Schema: "xallet.runtime.provider.v1", NodeID: inventory.NodeID,
				EntityID: inventory.EntityID, ProviderID: provider.EngineID,
				Health: provider.Health, Available: provider.Available,
				Version: provider.Version, Platform: provider.Platform,
				Interfaces:   append([]string(nil), provider.Interfaces...),
				Capabilities: append([]string(nil), provider.Capabilities...),
				Limitations:  append([]string(nil), provider.Limitations...),
				Error:        provider.Error, ObservedAt: provider.ObservedAt,
			})
		}
	}
	return values
}

func (s *Server) handleRuntimeProviders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	inventories, err := control.ListHostRuntimeInventories()
	if err != nil {
		routingError(w, err)
		return
	}
	providers := runtimeProviderViews(inventories)
	query := r.URL.Query()
	nodeID := strings.TrimSpace(query.Get("nodeId"))
	providerID := EngineID(strings.TrimSpace(query.Get("providerId")))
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
		if interfaceName != "" && !containsProviderInterface(provider.Interfaces, interfaceName) {
			continue
		}
		filtered = append(filtered, provider)
	}
	writeJSON(w, map[string]any{
		"schema": "xallet.runtime.providers.v1", "providers": filtered,
		"count": len(filtered), "observedAt": time.Now().UTC(),
		"links": map[string]string{"self": r.URL.RequestURI(), "inventories": "/api/inventories"},
	}, http.StatusOK)
}

func containsProviderInterface(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
