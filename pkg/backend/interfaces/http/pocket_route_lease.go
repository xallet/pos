package httpinterface

import (
	"net/http"
	"strings"
)

type PocketRouteLeaseSource interface {
	RouteLeases(string) ([]RouteLeaseView, error)
	PocketExists(string) bool
}

func NewPocketRouteLeaseHandler(source PocketRouteLeaseSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "pocket route lease source unavailable", http.StatusServiceUnavailable)
			return
		}
		const prefix = "/api/pockets/"
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, prefix), "/")
		parts := strings.Split(path, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] != "route-leases" {
			http.NotFound(w, r)
			return
		}
		if !source.PocketExists(parts[0]) {
			http.Error(w, "pocket not found", http.StatusNotFound)
			return
		}
		leases, err := source.RouteLeases(parts[0])
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, routeLeaseCollection(r, leases), http.StatusOK)
	})
}
