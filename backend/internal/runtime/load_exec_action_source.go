package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type loadExecActionInterfaceSource struct{ server *Server }

func (source loadExecActionInterfaceSource) ExecuteLoadAction(ctx context.Context, request httpinterface.LoadExecActionRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load execution source unavailable")
	}
	load, ok := source.server.store.GetRuntimeManifest(request.ID)
	if !ok {
		return loadExecSourceError(http.StatusNotFound, "Load not found"), nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadExecSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	var input struct {
		Command    []string `json:"command"`
		Replica    int      `json:"replica,omitempty"`
		GrantID    string   `json:"grantId,omitempty"`
		ApprovalID string   `json:"approvalId,omitempty"`
	}
	if err := decoder.Decode(&input); err != nil {
		return loadExecSourceError(http.StatusBadRequest, "invalid Load execution request"), nil
	}
	if err := validateRemoteExecCommand(input.Command); err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	placement, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if input.Replica < 0 {
		return loadExecSourceError(http.StatusBadRequest, "replica must be zero or greater"), nil
	}
	identity, err := source.server.store.LocalIdentity()
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if placement.TargetNodeID == identity.NodeID {
		result, execErr := source.server.executeContainerLoad(ctx, load, input.Replica, input.Command)
		if execErr != nil {
			return loadExecSourceError(routingErrorStatus(execErr), execErr.Error()), nil
		}
		return loadExecActionSourceJSON(http.StatusOK, result)
	}
	approval, authorized, err := control.AuthorizePocketAction(load, placement, "exec", input.GrantID, input.ApprovalID)
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if !authorized {
		return loadExecActionSourceJSON(http.StatusAccepted, approval)
	}
	result, err := source.server.dispatchRemoteLoadExec(ctx, control, placement, approval, input.Replica, input.Command)
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadExecActionSourceJSON(http.StatusOK, result)
}

func loadExecActionSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

var _ httpinterface.LoadExecActionSource = loadExecActionInterfaceSource{}
