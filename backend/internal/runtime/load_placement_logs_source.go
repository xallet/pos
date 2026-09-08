package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type loadPlacementLogsInterfaceSource struct{ server *Server }

func (source loadPlacementLogsInterfaceSource) GetLoadPlacementLogs(ctx context.Context, request httpinterface.LoadPlacementLogsRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load placement log source unavailable")
	}
	load, ok := source.server.store.GetRuntimeManifest(request.ID)
	if !ok {
		return loadPlacementLogsSourceError(http.StatusNotFound, "Load not found"), nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementLogsSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	var input struct {
		GrantID    string `json:"grantId,omitempty"`
		ApprovalID string `json:"approvalId,omitempty"`
		Tail       int    `json:"tail,omitempty"`
	}
	if err := decoder.Decode(&input); err != nil {
		return loadPlacementLogsSourceError(http.StatusBadRequest, "invalid Load placement log request"), nil
	}
	placement, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		return loadPlacementLogsSourceError(routingErrorStatus(err), err.Error()), nil
	}
	identity, err := source.server.store.LocalIdentity()
	if err != nil {
		return loadPlacementLogsSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if placement.TargetNodeID == identity.NodeID {
		tail := input.Tail
		if tail <= 0 {
			tail = 200
		}
		if tail > 1000 {
			tail = 1000
		}
		return loadPlacementLogsSourceJSON(http.StatusOK, RemoteLoadLogResult{
			LoadID: placement.LoadID, PocketID: placement.PocketID, NodeID: identity.NodeID,
			Logs: source.server.collectLoadLogs(ctx, load, tail), ObservedAt: control.now(),
		})
	}
	approval, authorized, err := control.AuthorizePocketAction(load, placement, "logs", input.GrantID, input.ApprovalID)
	if err != nil {
		return loadPlacementLogsSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if !authorized {
		return loadPlacementLogsSourceJSON(http.StatusAccepted, approval)
	}
	result, err := source.server.fetchRemoteLoadLogs(ctx, control, placement, approval.ID, input.Tail)
	if err != nil {
		return loadPlacementLogsSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementLogsSourceJSON(http.StatusOK, result)
}

func loadPlacementLogsSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func loadPlacementLogsSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.LoadPlacementLogsSource = loadPlacementLogsInterfaceSource{}
