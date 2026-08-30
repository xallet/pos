package httpinterface

import (
	"encoding/json"
	"net/http"
)

// ComputerMonitorSource provides privacy-safe node identity and Computer
// monitoring documents. It has no access to the kernel store or host probes.
type ComputerMonitorSource interface {
	LocalPeerIdentity() (json.RawMessage, error)
	ComputerMonitor() (json.RawMessage, error)
}

func NewLocalPeerIdentityHandler(source ComputerMonitorSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "computer monitor source unavailable", http.StatusServiceUnavailable)
			return
		}
		identity, err := source.LocalPeerIdentity()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, identity, http.StatusOK)
	})
}

func NewComputerMonitorHandler(source ComputerMonitorSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "computer monitor source unavailable", http.StatusServiceUnavailable)
			return
		}
		computers, err := source.ComputerMonitor()
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, computers, http.StatusOK)
	})
}
