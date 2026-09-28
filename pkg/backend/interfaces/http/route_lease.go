package httpinterface

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// RouteLeaseView is the public, provider-neutral reservation of one
// entity-visible route. Gateway credentials and provider-native listener
// details never cross the Interface Package boundary.
type RouteLeaseView struct {
	ID           string    `json:"id"`
	EntityID     string    `json:"entityId"`
	PocketID     string    `json:"pocketId"`
	RouteKey     string    `json:"routeKey"`
	SourceNodeID string    `json:"sourceNodeId"`
	TargetNodeID string    `json:"targetNodeId"`
	Network      string    `json:"network,omitempty"`
	FromService  string    `json:"fromService"`
	ToService    string    `json:"toService"`
	Endpoint     string    `json:"endpoint"`
	Hostname     string    `json:"hostname,omitempty"`
	Protocol     string    `json:"protocol"`
	Visibility   string    `json:"visibility,omitempty"`
	GatewayPort  int       `json:"gatewayPort,omitempty"`
	BackendPorts []int     `json:"backendPorts,omitempty"`
	Revision     int       `json:"revision"`
	Status       string    `json:"status"`
	ExpiresAt    time.Time `json:"expiresAt"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// RouteLeaseSource is the narrow read-only facade used by the route-lease
// Interface Package. The kernel retains route derivation, persistence, and
// gateway admission.
type RouteLeaseSource interface {
	RouteLeases(pocketID string) ([]RouteLeaseView, error)
	RouteLease(id string) (RouteLeaseView, bool, error)
}

func NewRouteLeaseHandler(source RouteLeaseSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if source == nil {
			http.Error(w, "route lease source unavailable", http.StatusServiceUnavailable)
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/route-leases"), "/")
		if path == "" {
			leases, err := source.RouteLeases(strings.TrimSpace(r.URL.Query().Get("pocketId")))
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			writeJSON(w, routeLeaseCollection(r, leases), http.StatusOK)
			return
		}
		lease, found, err := source.RouteLease(path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		if !found {
			http.Error(w, "route lease not found", http.StatusNotFound)
			return
		}
		writeJSON(w, lease, http.StatusOK)
	})
}

func routeLeaseCollection(r *http.Request, leases []RouteLeaseView) map[string]any {
	query := r.URL.Query()
	nodeID := strings.TrimSpace(query.Get("nodeId"))
	status := strings.TrimSpace(query.Get("status"))
	hostname := strings.TrimSpace(query.Get("hostname"))
	activeOnly, _ := strconv.ParseBool(query.Get("activeOnly"))
	filtered := make([]RouteLeaseView, 0, len(leases))
	for _, lease := range leases {
		if nodeID != "" && lease.SourceNodeID != nodeID && lease.TargetNodeID != nodeID {
			continue
		}
		if status != "" && lease.Status != status {
			continue
		}
		if hostname != "" && lease.Hostname != hostname {
			continue
		}
		if activeOnly && lease.Status != "active" {
			continue
		}
		filtered = append(filtered, lease)
	}
	return map[string]any{
		"schema": "xallet.route-leases.v1", "routeLeases": filtered,
		"count": len(filtered), "observedAt": time.Now().UTC(),
		"links": map[string]string{"self": r.URL.RequestURI()},
	}
}
