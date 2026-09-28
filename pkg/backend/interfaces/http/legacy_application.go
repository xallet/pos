package httpinterface

import (
	"net/http"
)

// NewRetiredApplicationHandler keeps the removed application API's migration
// response in the legacy Interface Package. The kernel no longer owns this
// HTTP representation; callers should use the Pocket interface instead.
func NewRetiredApplicationHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"error":       "the application API has been retired",
			"replacement": "/api/pockets",
		}, http.StatusGone)
	})
}
