package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
)

func (s *Server) routing() (*ControlPlane, bool) {
	control := s.store.ControlPlane()
	return control, control != nil
}

func replicationAppliedKind(events []ReplicationEvent, applied []string, kind string) bool {
	if len(events) == 0 || len(applied) == 0 {
		return false
	}
	appliedIDs := make(map[string]struct{}, len(applied))
	for _, id := range applied {
		appliedIDs[id] = struct{}{}
	}
	for _, event := range events {
		if event.Kind == kind {
			if _, ok := appliedIDs[event.ID]; ok {
				return true
			}
		}
	}
	return false
}

func replicationAffectsPocketReconciliation(events []ReplicationEvent, applied []string) bool {
	for _, kind := range []string{
		"HOST_RUNTIME_INVENTORY_UPDATED",
		"POCKET_INTENT_UPDATED",
		"LOAD_PLACEMENT_UPDATED",
		"LOAD_REPLICA_SET_UPDATED",
		// A distributed XNI route becomes eligible only when its provider's
		// replicated observation is fresh and ready. Wake the source consumer
		// immediately on that transition instead of waiting for the next timer.
		"LOAD_OBSERVATION_UPDATED",
		"ROUTE_LEASE_UPDATED",
	} {
		if replicationAppliedKind(events, applied, kind) {
			return true
		}
	}
	return false
}

func decodeBody(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		http.Error(w, "invalid request: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}

func routingError(w http.ResponseWriter, err error) {
	http.Error(w, err.Error(), routingErrorStatus(err))
}

func routingErrorStatus(err error) int {
	switch {
	case errors.Is(err, ErrRoutingResourceNotFound), errors.Is(err, ErrNodeNotFound), errors.Is(err, ErrWorkerHandoffNotFound), errors.Is(err, sql.ErrNoRows):
		return http.StatusNotFound
	case errors.Is(err, ErrNodeNotTrusted):
		return http.StatusForbidden
	case errors.Is(err, ErrControlPlaneNotConfigured), errors.Is(err, ErrInvalidDeliveryTransition), errors.Is(err, ErrCrossComputerStoragePlacement), errors.Is(err, ErrCrossComputerNetworkPlacement):
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}
