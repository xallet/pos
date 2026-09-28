package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	httpinterface "github.com/xallet/xallet/interfaces/http"
	packagekernel "github.com/xallet/xallet/kernel"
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
	result, err := source.server.acceptRemoteLoadExec(ctx, control, input)
	if err != nil {
		return loadExecSourceError(remoteControlRequestStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(result)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

// acceptRemoteLoadExec is the transport-neutral domain entrypoint shared by
// the HTTP control interface and authenticated Node-control RPC.
func (s *Server) acceptRemoteLoadExec(ctx context.Context, control *ControlPlane, input RemoteLoadExecInput) (RemoteLoadExecResult, error) {
	if input.SourceNodeID == "" || input.LoadID == "" || input.PlacementRevision <= 0 ||
		input.ApprovalID == "" || input.Nonce == "" || input.Signature == "" {
		return RemoteLoadExecResult{}, remoteControlRequestFailure(http.StatusBadRequest, "sourceNodeId, loadId, placementRevision, approvalId, nonce, and signature are required")
	}
	if err := validateRemoteExecCommand(input.Command); err != nil {
		return RemoteLoadExecResult{}, err
	}
	sourceNode, entity, identity, err := s.validateRemoteLoadSource(control, input.SourceNodeID)
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	if err := verifyRemoteLoadExecSignature(sourceNode, input); err != nil {
		return RemoteLoadExecResult{}, err
	}
	placement, err := control.GetLoadPlacement(input.LoadID)
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	if placement.EntityID != entity.ID || placement.TargetNodeID != identity.NodeID ||
		placement.Revision != input.PlacementRevision || placement.PocketID != input.PocketID {
		return RemoteLoadExecResult{}, remoteControlRequestFailure(http.StatusBadRequest, "remote Load execution request does not match the current local placement")
	}
	load, ok := s.store.GetRuntimeManifest(input.LoadID)
	if !ok {
		return RemoteLoadExecResult{}, remoteControlRequestFailure(http.StatusNotFound, "Load not found")
	}
	approval, err := resolveRemoteLoadExecApproval(control, input)
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	request := loadActionAuthorizationRequest(load, placement, "", "exec", "", approval.ID)
	if err := packagekernel.ValidateLoadApproval(approval, request); err != nil || approval.Status != LoadApprovalApproved {
		return RemoteLoadExecResult{}, remoteControlRequestFailure(http.StatusForbidden, "Load execution access is not approved")
	}
	_ = control.remoteLoadNonceRepository().PruneRemoteLoadLogNonces(control.now().Add(-24 * time.Hour))
	inserted, err := control.remoteLoadNonceRepository().RecordRemoteLoadLogNonce(packagekernel.RemoteLoadNonce{
		Nonce: "exec:" + input.Nonce, SourceNodeID: sourceNode.NodeID, LoadID: load.ID, CreatedAt: control.now(),
	})
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	if !inserted {
		return RemoteLoadExecResult{}, remoteControlRequestFailure(http.StatusConflict, "remote Load execution request was already used")
	}
	result, err := s.executeContainerLoad(ctx, load, input.Replica, input.Command)
	if err != nil {
		return RemoteLoadExecResult{}, err
	}
	control.audit(entity.ID, "REMOTE_LOAD_EXECUTED", load.ID, map[string]any{
		"sourceNodeId": sourceNode.NodeID, "approvalId": approval.ID, "replica": result.Replica,
		"commandDigest": remoteExecCommandDigest(input.Command), "argumentCount": len(input.Command),
	})
	return result, nil
}

func loadExecSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.LoadExecSource = loadExecInterfaceSource{}
