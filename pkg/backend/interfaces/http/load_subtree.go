package httpinterface

import (
	"net/http"
	"strings"
)

// NewLoadSubtreeHandler owns the stable Load paths while allowing legacy
// provider-specific Load operations to remain behind the compatibility
// handler until they are extracted into their own Interface Package.
func NewLoadSubtreeHandler(source LoadDetailSource, legacy http.Handler) http.Handler {
	get := NewLoadDetailHandler(source, "get")
	byService := NewLoadDetailHandler(source, "get-by-service")
	status := NewLoadDetailHandler(source, "status")
	start := NewLoadDetailHandler(source, "start")
	stop := NewLoadDetailHandler(source, "stop")
	restart := NewLoadDetailHandler(source, "restart")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/loads/"), "/")
		parts := strings.Split(path, "/")
		switch {
		case len(parts) == 1 && parts[0] != "":
			get.ServeHTTP(w, r)
		case len(parts) == 2 && parts[0] == "by-service-id" && parts[1] != "":
			byService.ServeHTTP(w, r)
		case len(parts) == 2 && parts[1] == "status":
			status.ServeHTTP(w, r)
		case len(parts) == 2 && parts[1] == "start":
			start.ServeHTTP(w, r)
		case len(parts) == 2 && parts[1] == "stop":
			stop.ServeHTTP(w, r)
		case len(parts) == 2 && parts[1] == "restart":
			restart.ServeHTTP(w, r)
		case len(parts) == 2 && parts[1] == "exec":
			// The dedicated exec route is registered before this subtree in the
			// runtime facade. Keep this case as a method-safe fallback for hosts
			// that mount the subtree directly.
			http.NotFound(w, r)
		case legacy != nil:
			legacy.ServeHTTP(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}
