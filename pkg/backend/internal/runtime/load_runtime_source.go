package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	httpinterface "github.com/xallet/xallet/interfaces/http"
	packagekernel "github.com/xallet/xallet/kernel"
)

type loadRuntimeInterfaceSource struct{ server *Server }

func (source loadRuntimeInterfaceSource) GetLoadLogs(ctx context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, errResponse := source.load(id)
	if errResponse != nil {
		return *errResponse, nil
	}
	state, _ := source.server.store.Get(load.ID)
	logs := append([]string(nil), state.Logs...)
	if driver, err := source.server.supervisor.driverFor(load); err == nil && driver.Kind == DriverOCI {
		if output, err := source.server.supervisor.ociLogs(ctx, load.ID, 200); err == nil && strings.TrimSpace(output) != "" {
			logs = append(logs, output)
		}
	}
	payload, err := json.Marshal(map[string]any{"loadId": load.ID, "logs": logs})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source loadRuntimeInterfaceSource) SetLoadDesired(ctx context.Context, request httpinterface.LoadDesiredRequest) (httpinterface.InterfaceResponse, error) {
	load, errResponse := source.load(request.ID)
	if errResponse != nil {
		return *errResponse, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	var input struct {
		Status LoadStatus `json:"status"`
	}
	if err := decoder.Decode(&input); err != nil {
		return loadSourceError(http.StatusBadRequest, "invalid desired-state payload"), nil
	}
	state, err := source.server.supervisor.SetDesired(load, input.Status)
	if err != nil {
		payload, marshalErr := json.Marshal(map[string]any{"state": state, "error": err.Error()})
		return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusBadRequest}, marshalErr
	}
	return loadSourceJSON(http.StatusAccepted, state)
}

func (source loadRuntimeInterfaceSource) AcceptRemoteLoadLogs(ctx context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("remote Load log source unavailable")
	}
	control, ok := source.server.routing()
	if !ok {
		return loadSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var input RemoteLoadLogInput
	if err := decoder.Decode(&input); err != nil {
		return loadSourceError(http.StatusBadRequest, "invalid remote Load log request"), nil
	}
	result, err := source.server.acceptRemoteLoadLogs(ctx, control, input)
	if err != nil {
		return loadSourceError(remoteControlRequestStatus(err), err.Error()), nil
	}
	return loadSourceJSON(http.StatusOK, result)
}

// acceptRemoteLoadLogs is the transport-neutral domain entrypoint shared by
// the public HTTP interface and authenticated Node-control RPC.
func (s *Server) acceptRemoteLoadLogs(ctx context.Context, control *ControlPlane, input RemoteLoadLogInput) (RemoteLoadLogResult, error) {
	if input.SourceNodeID == "" || input.LoadID == "" || input.PlacementRevision <= 0 || input.ApprovalID == "" || input.Nonce == "" || input.Signature == "" {
		return RemoteLoadLogResult{}, remoteControlRequestFailure(http.StatusBadRequest, "sourceNodeId, loadId, placementRevision, approvalId, nonce, and signature are required")
	}
	if input.Tail <= 0 || input.Tail > 1000 {
		return RemoteLoadLogResult{}, remoteControlRequestFailure(http.StatusBadRequest, "tail must be between 1 and 1000")
	}
	sourceNode, entity, identity, err := s.validateRemoteLoadSource(control, input.SourceNodeID)
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	if err := verifyRemoteLoadLogSignature(sourceNode, input); err != nil {
		return RemoteLoadLogResult{}, err
	}
	placement, err := control.GetLoadPlacement(input.LoadID)
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	if placement.EntityID != entity.ID || placement.TargetNodeID != identity.NodeID || placement.Revision != input.PlacementRevision || (input.PocketID != "" && input.PocketID != placement.PocketID) {
		return RemoteLoadLogResult{}, remoteControlRequestFailure(http.StatusBadRequest, "remote Load log request does not match the current local placement")
	}
	load, ok := s.store.GetRuntimeManifest(input.LoadID)
	if !ok {
		return RemoteLoadLogResult{}, remoteControlRequestFailure(http.StatusNotFound, "Load not found")
	}
	approval, err := control.GetLoadApproval(input.ApprovalID)
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	request := loadActionAuthorizationRequest(load, placement, "", "logs", "", approval.ID)
	if err := packagekernel.ValidateLoadApproval(approval, request); err != nil || approval.Status != LoadApprovalApproved {
		return RemoteLoadLogResult{}, remoteControlRequestFailure(http.StatusForbidden, "Load log access is not approved")
	}
	_ = control.remoteLoadLogNonceRepository().PruneRemoteLoadLogNonces(control.now().Add(-24 * time.Hour))
	inserted, err := control.remoteLoadLogNonceRepository().RecordRemoteLoadLogNonce(packagekernel.RemoteLoadLogNonce{Nonce: input.Nonce, SourceNodeID: sourceNode.NodeID, LoadID: load.ID, CreatedAt: control.now()})
	if err != nil {
		return RemoteLoadLogResult{}, err
	}
	if !inserted {
		return RemoteLoadLogResult{}, remoteControlRequestFailure(http.StatusConflict, "remote Load log request was already used")
	}
	logs := s.collectLoadLogs(ctx, load, input.Tail)
	control.audit(entity.ID, "REMOTE_LOAD_LOGS_READ", load.ID, map[string]any{"sourceNodeId": sourceNode.NodeID, "approvalId": approval.ID, "tail": input.Tail})
	return RemoteLoadLogResult{LoadID: placement.LoadID, PocketID: placement.PocketID, NodeID: identity.NodeID, Logs: logs, ObservedAt: control.now()}, nil
}

func (source loadRuntimeInterfaceSource) load(id string) (Manifest, *httpinterface.InterfaceResponse) {
	if source.server == nil || source.server.store == nil {
		response := httpinterface.InterfaceResponse{Payload: []byte(`{"error":"Load source unavailable"}`), Status: http.StatusServiceUnavailable}
		return Manifest{}, &response
	}
	if _, err := uuid.Parse(id); err != nil {
		response := loadSourceError(http.StatusBadRequest, "load id must be a UUID")
		return Manifest{}, &response
	}
	load, ok := source.server.store.GetRuntimeManifest(id)
	if !ok {
		response := loadSourceError(http.StatusNotFound, "Load not found")
		return Manifest{}, &response
	}
	return load, nil
}

var _ httpinterface.LoadRuntimeSource = loadRuntimeInterfaceSource{}
var _ httpinterface.LoadRemoteLogsSource = loadRuntimeInterfaceSource{}

type remoteControlRequestError struct {
	status  int
	message string
}

func (err *remoteControlRequestError) Error() string { return err.message }

func remoteControlRequestFailure(status int, message string) error {
	return &remoteControlRequestError{status: status, message: message}
}

func remoteControlRequestStatus(err error) int {
	var requestError *remoteControlRequestError
	if errors.As(err, &requestError) && requestError.status > 0 {
		return requestError.status
	}
	return routingErrorStatus(err)
}
