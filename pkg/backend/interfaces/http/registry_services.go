package httpinterface

import (
	"encoding/json"
	"net/http"
)

// RegistryServicesSource exposes the resolved service registry as a
// normalized public document. Registry loading, trust evaluation, and source
// configuration remain kernel responsibilities.
type RegistryServicesSource interface {
	RegistryServices() (json.RawMessage, error)
}

func NewRegistryServicesHandler(source RegistryServicesSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "registry services source unavailable", http.StatusServiceUnavailable)
			return
		}
		value, err := source.RegistryServices()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, value, http.StatusOK)
	})
}
