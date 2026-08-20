package runtime

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (s *Server) handleRouteLeases(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/route-leases"), "/")
	if path == "" {
		s.writeRouteLeaseCollection(w, r, control, r.URL.Query().Get("pocketId"), "")
		return
	}
	value, err := control.GetRouteLease(path)
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, value, http.StatusOK)
}

func (s *Server) writeRouteLeaseCollection(w http.ResponseWriter, r *http.Request, control *ControlPlane, pocketID, forcedNodeID string) {
	values, err := control.ListRouteLeases(pocketID)
	if err != nil {
		routingError(w, err)
		return
	}
	query := r.URL.Query()
	nodeID := strings.TrimSpace(forcedNodeID)
	if nodeID == "" {
		nodeID = strings.TrimSpace(query.Get("nodeId"))
	}
	status := strings.TrimSpace(query.Get("status"))
	hostname := strings.TrimSpace(query.Get("hostname"))
	activeOnly, _ := strconv.ParseBool(query.Get("activeOnly"))
	filtered := make([]RouteLease, 0, len(values))
	for _, value := range values {
		if nodeID != "" && value.SourceNodeID != nodeID && value.TargetNodeID != nodeID {
			continue
		}
		if status != "" && string(value.Status) != status {
			continue
		}
		if hostname != "" && value.Hostname != hostname {
			continue
		}
		if activeOnly && value.Status != RouteLeaseActive {
			continue
		}
		filtered = append(filtered, value)
	}
	writeJSON(w, map[string]any{
		"schema":      "xallet.route-leases.v1",
		"routeLeases": filtered,
		"count":       len(filtered),
		"observedAt":  time.Now().UTC(),
		"links": map[string]string{
			"self": r.URL.RequestURI(),
		},
	}, http.StatusOK)
}
