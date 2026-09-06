package httpinterface

import (
	"context"
	"net/http"
	"strings"
)

type LoadPlacementReadRequest struct {
	ID              string
	PreferredNodeID string
}

type LoadPlacementReadSource interface {
	GetLoadPlacement(context.Context, string) (InterfaceResponse, error)
	GetPlacementCandidates(context.Context, LoadPlacementReadRequest) (InterfaceResponse, error)
	GetLoadObservations(context.Context, string) (InterfaceResponse, error)
	GetFailoverAssessment(context.Context, string) (InterfaceResponse, error)
	GetLoadReplicaSet(context.Context, string) (InterfaceResponse, error)
}

func NewLoadPlacementHandler(source LoadPlacementReadSource, action string, fallback http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "Load placement source unavailable", http.StatusServiceUnavailable)
			return
		}
		if r.Method != http.MethodGet {
			if fallback != nil {
				fallback.ServeHTTP(w, r)
				return
			}
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		id := r.PathValue("loadID")
		if id == "" {
			id = loadIDFromPath(r.URL.Path)
		}
		if id == "" || strings.Contains(id, "/") {
			http.NotFound(w, r)
			return
		}
		var (
			response InterfaceResponse
			err      error
		)
		switch action {
		case "placement":
			response, err = source.GetLoadPlacement(r.Context(), id)
		case "candidates":
			response, err = source.GetPlacementCandidates(r.Context(), LoadPlacementReadRequest{ID: id, PreferredNodeID: strings.TrimSpace(r.URL.Query().Get("preferredNodeId"))})
		case "observations":
			response, err = source.GetLoadObservations(r.Context(), id)
		case "failover":
			response, err = source.GetFailoverAssessment(r.Context(), id)
		case "replicas":
			response, err = source.GetLoadReplicaSet(r.Context(), id)
		default:
			http.NotFound(w, r)
			return
		}
		writeInterfaceResponse(w, r, response, err)
	})
}

func loadIDFromPath(path string) string {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/loads/"), "/"), "/")
	if len(parts) == 0 {
		return ""
	}
	return parts[0]
}
