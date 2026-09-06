package httpinterface

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
)

// ReplicationSource is the narrow facade for trusted-node replication and
// control-event synchronization. The Interface Package owns the wire paths
// and query validation; the kernel source owns signatures, trust, persistence,
// and reconciliation wake-ups.
type ReplicationSource interface {
	PullReplication(context.Context, string, string, int, string) (InterfaceResponse, error)
	PushReplication(context.Context, json.RawMessage) (InterfaceResponse, error)
	ListReplicationPeers(context.Context) (InterfaceResponse, error)
	ListSyncEvents(context.Context, string, int, int) (InterfaceResponse, error)
	PushSyncEvents(context.Context, json.RawMessage) (InterfaceResponse, error)
}

// NewReplicationHandler owns the replication and sync HTTP endpoints while
// keeping the control-plane database and peer credentials behind the source.
func NewReplicationHandler(source ReplicationSource) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if source == nil {
			http.Error(w, "replication source unavailable", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/api/replication/events":
			var response InterfaceResponse
			var err error
			switch r.Method {
			case http.MethodGet:
				limit, ok := optionalNonNegativeInt(r.URL.Query().Get("limit"), 0)
				if !ok {
					http.Error(w, "invalid limit", http.StatusBadRequest)
					return
				}
				response, err = source.PullReplication(r.Context(), r.URL.Query().Get("nodeId"), r.URL.Query().Get("after"), limit, r.Header.Get("X-Xallet-Signature"))
			case http.MethodPost:
				body, ok := readInterfaceBody(w, r)
				if !ok {
					return
				}
				response, err = source.PushReplication(r.Context(), body)
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			writeInterfaceResponse(w, r, response, err)
		case "/api/replication/peers":
			if r.Method != http.MethodGet {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			response, err := source.ListReplicationPeers(r.Context())
			writeInterfaceResponse(w, r, response, err)
		case "/api/sync/events":
			var response InterfaceResponse
			var err error
			switch r.Method {
			case http.MethodGet:
				limit, ok := optionalNonNegativeInt(r.URL.Query().Get("limit"), 100)
				if !ok {
					http.Error(w, "invalid limit", http.StatusBadRequest)
					return
				}
				waitMs, ok := optionalBoundedInt(r.URL.Query().Get("waitMs"), 0, 30000)
				if !ok {
					http.Error(w, "invalid waitMs", http.StatusBadRequest)
					return
				}
				response, err = source.ListSyncEvents(r.Context(), r.URL.Query().Get("after"), limit, waitMs)
			case http.MethodPost:
				body, ok := readInterfaceBody(w, r)
				if !ok {
					return
				}
				response, err = source.PushSyncEvents(r.Context(), body)
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			writeInterfaceResponse(w, r, response, err)
		default:
			http.NotFound(w, r)
		}
	})
}

func optionalNonNegativeInt(raw string, fallback int) (int, bool) {
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.Atoi(raw)
	return value, err == nil && value >= 0
}

func optionalBoundedInt(raw string, fallback, maximum int) (int, bool) {
	value, ok := optionalNonNegativeInt(raw, fallback)
	return value, ok && value <= maximum
}
