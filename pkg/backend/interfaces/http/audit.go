package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
)

// AuditSource exposes the already-redacted audit feed without giving the
// Interface Package access to the kernel store or audit implementation.
type AuditSource interface {
	ListAudit(context.Context) (json.RawMessage, error)
}

func NewAuditHandler(source AuditSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/audit" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "audit source unavailable", http.StatusServiceUnavailable)
			return
		}
		payload, err := source.ListAudit(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeRawJSON(w, payload, http.StatusOK)
	})
}
