package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type replicationInterfaceSource struct{ server *Server }

func (source replicationInterfaceSource) PullReplication(_ context.Context, nodeID, after string, limit int, signature string) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("replication source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	if err := control.VerifyReplicationPull(nodeID, after, signature); err != nil {
		return replicationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	events, next, err := control.ListReplicationEvents(parseReplicationCursor(after), limit)
	if err != nil {
		return replicationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	sourceNodeID, batchSignature, err := control.SignReplicationBatch(events)
	if err != nil {
		return replicationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return marshalReplicationResponse(http.StatusOK, map[string]any{
		"sourceNodeId": sourceNodeID,
		"events":       events,
		"signature":    batchSignature,
		"nextCursor":   next,
	})
}

func (source replicationInterfaceSource) PushReplication(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("replication source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	var input ReplicationBatchInput
	if err := decodeReplicationPayload(body, &input); err != nil {
		return replicationSourceError(http.StatusBadRequest, "invalid replication payload"), nil
	}
	result, err := control.IngestReplication(input)
	if err != nil {
		return replicationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if replicationAffectsPocketReconciliation(input.Events, result.Applied) {
		if source.server.supervisor != nil {
			source.server.supervisor.WakeReconciler()
		}
	}
	return marshalReplicationResponse(http.StatusCreated, result)
}

func (source replicationInterfaceSource) ListReplicationPeers(_ context.Context) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("replication source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	values, err := control.ListReplicationPeers()
	if err != nil {
		return replicationSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return marshalReplicationResponse(http.StatusOK, map[string]any{"peers": values})
}

func (source replicationInterfaceSource) ListSyncEvents(ctx context.Context, after string, limit, waitMs int) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.controlEvents == nil {
		return httpinterface.InterfaceResponse{}, errors.New("sync source unavailable")
	}
	events := source.server.controlEvents.ListControlEvents(after, limit)
	waited := false
	if len(events) == 0 && waitMs > 0 {
		waited = true
		waitContext, cancel := context.WithTimeout(ctx, time.Duration(waitMs)*time.Millisecond)
		deferred, err := source.server.controlEvents.WaitForControlEvents(waitContext, after, limit)
		cancel()
		if err == nil {
			events = deferred
		}
	}
	nextCursor := ""
	if len(events) > 0 {
		nextCursor = events[len(events)-1].ID
	}
	return marshalReplicationResponse(http.StatusOK, map[string]any{"events": events, "nextCursor": nextCursor, "waited": waited})
}

func (source replicationInterfaceSource) PushSyncEvents(ctx context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.controlEvents == nil {
		return httpinterface.InterfaceResponse{}, errors.New("sync source unavailable")
	}
	var input SyncEventBatchInput
	if err := decodeReplicationPayload(body, &input); err != nil {
		return replicationSourceError(http.StatusBadRequest, "invalid sync event payload"), nil
	}
	if input.SourceNodeID == "" {
		return replicationSourceError(http.StatusBadRequest, "sourceNodeId is required"), nil
	}
	result, err := source.server.controlEvents.IngestControlEvents(input)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, ErrNodeNotFound):
			status = http.StatusNotFound
		case errors.Is(err, ErrNodeNotTrusted):
			status = http.StatusForbidden
		case errors.Is(err, ErrInvalidControlEvent):
			status = http.StatusBadRequest
		}
		return replicationSourceError(status, err.Error()), nil
	}
	if err := source.server.materializeLinkContextEvents(ctx, result.Ingested); err != nil {
		return replicationSourceError(http.StatusInternalServerError, err.Error()), nil
	}
	return marshalReplicationResponse(http.StatusCreated, result)
}

func decodeReplicationPayload(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func marshalReplicationResponse(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func replicationSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.ReplicationSource = replicationInterfaceSource{}
