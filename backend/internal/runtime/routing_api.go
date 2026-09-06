package runtime

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) routing() (*ControlPlane, bool) {
	control := s.store.ControlPlane()
	return control, control != nil
}

func (s *Server) handleReplication(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", 503)
		return
	}
	switch r.Method {
	case http.MethodGet:
		afterText := r.URL.Query().Get("after")
		if err := control.VerifyReplicationPull(r.URL.Query().Get("nodeId"), afterText, r.Header.Get("X-Xallet-Signature")); err != nil {
			routingError(w, err)
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		events, next, err := control.ListReplicationEvents(parseReplicationCursor(afterText), limit)
		if err != nil {
			routingError(w, err)
			return
		}
		sourceNodeID, signature, err := control.SignReplicationBatch(events)
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, map[string]any{"sourceNodeId": sourceNodeID, "events": events, "signature": signature, "nextCursor": next}, 200)
	case http.MethodPost:
		var input ReplicationBatchInput
		if !decodeBody(w, r, &input) {
			return
		}
		result, err := control.IngestReplication(input)
		if err != nil {
			routingError(w, err)
			return
		}
		if replicationAffectsPocketReconciliation(input.Events, result.Applied) {
			// A peer Computer, portable Pocket intent, or placement decision has
			// changed. Wake now so locally materialized Pocket state and
			// placement checks use it rather than waiting for the periodic
			// supervisor pass. Reconciliation still obeys desired state and the
			// existing grant/approval path, so intent replication alone is inert.
			s.supervisor.WakeReconciler()
		}
		writeJSON(w, result, 201)
	default:
		http.Error(w, "method not allowed", 405)
	}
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

func (s *Server) handleReplicationPeers(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", 503)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", 405)
		return
	}
	values, err := control.ListReplicationPeers()
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, map[string]any{"peers": values}, 200)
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

func (s *Server) handleDeliveries(w http.ResponseWriter, r *http.Request) {
	control, ok := s.routing()
	if !ok {
		http.Error(w, "routing unavailable", 503)
		return
	}
	suffix := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/deliveries"), "/")
	if suffix == "" {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", 405)
			return
		}
		values, err := control.ListDeliveries()
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, map[string]any{"deliveries": values}, 200)
		return
	}
	parts := strings.Split(suffix, "/")
	if len(parts) == 1 && r.Method == http.MethodGet {
		value, err := control.GetDelivery(parts[0])
		if err != nil {
			routingError(w, err)
			return
		}
		writeJSON(w, value, 200)
		return
	}
	if len(parts) != 2 || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var value Delivery
	var err error
	switch parts[1] {
	case "approve":
		value, err = control.ApproveDelivery(parts[0])
	case "reject":
		value, err = control.RejectDelivery(parts[0])
	case "retry":
		value, err = control.RetryDelivery(parts[0])
	default:
		http.NotFound(w, r)
		return
	}
	if err != nil {
		routingError(w, err)
		return
	}
	writeJSON(w, value, 200)
}
