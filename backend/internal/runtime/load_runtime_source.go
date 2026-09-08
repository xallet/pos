package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	packagekernel "github.com/akive/xallet/backend/kernel"
	"github.com/google/uuid"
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
	if input.SourceNodeID == "" || input.LoadID == "" || input.PlacementRevision <= 0 || input.ApprovalID == "" || input.Nonce == "" || input.Signature == "" {
		return loadSourceError(http.StatusBadRequest, "sourceNodeId, loadId, placementRevision, approvalId, nonce, and signature are required"), nil
	}
	if input.Tail <= 0 || input.Tail > 1000 {
		return loadSourceError(http.StatusBadRequest, "tail must be between 1 and 1000"), nil
	}
	sourceNode, entity, identity, err := source.server.validateRemoteLoadSource(control, input.SourceNodeID)
	if err != nil {
		return loadSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if err := verifyRemoteLoadLogSignature(sourceNode, input); err != nil {
		return loadSourceError(routingErrorStatus(err), err.Error()), nil
	}
	placement, err := control.GetLoadPlacement(input.LoadID)
	if err != nil {
		return loadSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if placement.EntityID != entity.ID || placement.TargetNodeID != identity.NodeID || placement.Revision != input.PlacementRevision || (input.PocketID != "" && input.PocketID != placement.PocketID) {
		return loadSourceError(http.StatusBadRequest, "remote Load log request does not match the current local placement"), nil
	}
	load, ok := source.server.store.GetRuntimeManifest(input.LoadID)
	if !ok {
		return loadSourceError(http.StatusNotFound, "Load not found"), nil
	}
	approval, err := control.GetLoadApproval(input.ApprovalID)
	if err != nil {
		return loadSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if err := validateLoadApproval(approval, load, placement, "logs"); err != nil || approval.Status != LoadApprovalApproved {
		return loadSourceError(http.StatusForbidden, "Load log access is not approved"), nil
	}
	_ = control.remoteLoadLogNonceRepository().PruneRemoteLoadLogNonces(control.now().Add(-24 * time.Hour))
	inserted, err := control.remoteLoadLogNonceRepository().RecordRemoteLoadLogNonce(packagekernel.RemoteLoadLogNonce{Nonce: input.Nonce, SourceNodeID: sourceNode.NodeID, LoadID: load.ID, CreatedAt: control.now()})
	if err != nil {
		return loadSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if !inserted {
		return loadSourceError(http.StatusConflict, "remote Load log request was already used"), nil
	}
	logs := source.server.collectLoadLogs(ctx, load, input.Tail)
	control.audit(entity.ID, "REMOTE_LOAD_LOGS_READ", load.ID, map[string]any{"sourceNodeId": sourceNode.NodeID, "approvalId": approval.ID, "tail": input.Tail})
	return loadSourceJSON(http.StatusOK, RemoteLoadLogResult{LoadID: placement.LoadID, PocketID: placement.PocketID, NodeID: identity.NodeID, Logs: logs, ObservedAt: control.now()})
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
