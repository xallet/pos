package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
)

// EngineInventorySource is the narrow observation facade for the legacy OCI
// engine endpoints. The source owns probing and the resulting Computer
// inventory publication; this Interface Package owns HTTP method dispatch and
// response representation.
type EngineInventorySource interface {
	EngineInventories(context.Context, bool) ([]json.RawMessage, error)
}

func NewEngineInventoriesHandler(source EngineInventorySource) http.Handler {
	return engineInventoryHandler(source, http.MethodGet, false)
}

func NewEngineProbeHandler(source EngineInventorySource) http.Handler {
	return engineInventoryHandler(source, http.MethodPost, true)
}

func engineInventoryHandler(source EngineInventorySource, method string, refresh bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "engine inventory source unavailable", http.StatusServiceUnavailable)
			return
		}
		engines, err := source.EngineInventories(r.Context(), refresh)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, map[string]any{"engines": engines}, http.StatusOK)
	})
}
