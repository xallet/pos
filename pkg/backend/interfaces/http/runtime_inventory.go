package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
)

// RuntimeInventorySource is the narrow kernel facade needed by the legacy
// inventory Interface Package. Inventory documents are already normalized and
// privacy-safe before they cross this boundary; the Interface Package owns the
// HTTP method, collection envelope, and error representation.
type RuntimeInventorySource interface {
	RuntimeInventories() ([]json.RawMessage, error)
	RefreshLocalRuntimeInventory(context.Context) (json.RawMessage, error)
}

// NewRuntimeInventoriesHandler serves the collection of observed Computer
// inventories. It intentionally has no access to the control-plane store or
// provider implementations.
func NewRuntimeInventoriesHandler(source RuntimeInventorySource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "runtime inventory source unavailable", http.StatusServiceUnavailable)
			return
		}
		inventories, err := source.RuntimeInventories()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, map[string]any{"inventories": inventories}, http.StatusOK)
	})
}

// NewLocalRuntimeInventoryHandler exposes an explicit local observation
// refresh. The source owns the bounded probe and reconciliation wake-up; this
// handler owns only the public HTTP interaction.
func NewLocalRuntimeInventoryHandler(source RuntimeInventorySource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "runtime inventory source unavailable", http.StatusServiceUnavailable)
			return
		}
		inventory, err := source.RefreshLocalRuntimeInventory(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, inventory, http.StatusOK)
	})
}
