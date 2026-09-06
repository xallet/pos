package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	packagekernel "github.com/akive/xallet/backend/kernel"
)

type loadExecInterfaceSource struct{ server *Server }

func (source loadExecInterfaceSource) ExecuteLoad(ctx context.Context, request httpinterface.LoadExecRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load execution source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return loadExecSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	var input RemoteLoadExecInput
	if err := decoder.Decode(&input); err != nil {
		return loadExecSourceError(http.StatusBadRequest, "invalid Load execution request"), nil
	}
	if input.SourceNodeID == "" || input.LoadID == "" || input.PlacementRevision <= 0 ||
		input.ApprovalID == "" || input.Nonce == "" || input.Signature == "" {
		return loadExecSourceError(http.StatusBadRequest, "sourceNodeId, loadId, placementRevision, approvalId, nonce, and signature are required"), nil
	}
	if err := validateRemoteExecCommand(input.Command); err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	sourceNode, entity, identity, err := source.server.validateRemoteLoadSource(control, input.SourceNodeID)
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if err := verifyRemoteLoadExecSignature(sourceNode, input); err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	placement, err := control.GetLoadPlacement(input.LoadID)
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if placement.EntityID != entity.ID || placement.TargetNodeID != identity.NodeID ||
		placement.Revision != input.PlacementRevision || placement.PocketID != input.PocketID {
		return loadExecSourceError(http.StatusBadRequest, "remote Load execution request does not match the current local placement"), nil
	}
	load, ok := source.server.store.GetRuntimeManifest(input.LoadID)
	if !ok {
		return loadExecSourceError(http.StatusNotFound, "Load not found"), nil
	}
	approval, err := resolveRemoteLoadExecApproval(control, input)
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if err := validateLoadApproval(approval, load, placement, "exec"); err != nil || approval.Status != LoadApprovalApproved {
		return loadExecSourceError(http.StatusForbidden, "Load execution access is not approved"), nil
	}
	_ = control.remoteLoadNonceRepository().PruneRemoteLoadLogNonces(control.now().Add(-24 * time.Hour))
	inserted, err := control.remoteLoadNonceRepository().RecordRemoteLoadLogNonce(packagekernel.RemoteLoadNonce{
		Nonce: "exec:" + input.Nonce, SourceNodeID: sourceNode.NodeID, LoadID: load.ID, CreatedAt: control.now(),
	})
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if !inserted {
		return loadExecSourceError(http.StatusConflict, "remote Load execution request was already used"), nil
	}
	result, err := source.server.executeContainerLoad(ctx, load, input.Replica, input.Command)
	if err != nil {
		return loadExecSourceError(routingErrorStatus(err), err.Error()), nil
	}
	control.audit(entity.ID, "REMOTE_LOAD_EXECUTED", load.ID, map[string]any{
		"sourceNodeId": sourceNode.NodeID, "approvalId": approval.ID, "replica": result.Replica,
		"commandDigest": remoteExecCommandDigest(input.Command), "argumentCount": len(input.Command),
	})
	payload, err := json.Marshal(result)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func loadExecSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.LoadExecSource = loadExecInterfaceSource{}
