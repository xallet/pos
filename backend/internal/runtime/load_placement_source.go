package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type loadPlacementInterfaceSource struct{ server *Server }

func (source loadPlacementInterfaceSource) GetLoadPlacement(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	value, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, value)
}

func (source loadPlacementInterfaceSource) GetPlacementCandidates(_ context.Context, request httpinterface.LoadPlacementReadRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	driver, err := source.server.supervisor.driverFor(load)
	if err != nil || !placementDriverSupported(driver) {
		return loadPlacementSourceError(http.StatusUnprocessableEntity, "load does not have a placeable execution Package"), nil
	}
	assessment, err := control.AssessLoadPlacement(load, driver, LoadPlacementInput{PreferredNodeID: request.PreferredNodeID})
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, assessment)
}

func (source loadPlacementInterfaceSource) GetLoadObservations(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	values, err := control.ListLoadObservations(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, map[string]any{"observations": values})
}

func (source loadPlacementInterfaceSource) GetFailoverAssessment(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	assessment, err := control.AssessLoadFailover(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, assessment)
}

func (source loadPlacementInterfaceSource) GetLoadReplicaSet(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(id)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	value, err := control.GetLoadReplicaSet(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, value)
}

func (source loadPlacementInterfaceSource) load(id string) (Manifest, *httpinterface.InterfaceResponse) {
	load, response := (loadRuntimeInterfaceSource{server: source.server}).load(id)
	return load, response
}

func loadPlacementSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func loadPlacementSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

func (source loadPlacementInterfaceSource) PlanLoadPlacement(_ context.Context, request httpinterface.LoadPlacementMutationRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	var input LoadPlacementInput
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return loadPlacementSourceError(http.StatusBadRequest, "invalid placement request"), nil
	}
	driver, err := source.server.supervisor.driverFor(load)
	if err != nil || !placementDriverSupported(driver) {
		return loadPlacementSourceError(http.StatusUnprocessableEntity, "load does not have a placeable execution Package"), nil
	}
	value, err := control.PlanLoadPlacement(load, driver, input)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, value)
}

func (source loadPlacementInterfaceSource) MoveLoadPlacement(_ context.Context, request httpinterface.LoadPlacementMutationRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	var input LoadPlacementMoveInput
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return loadPlacementSourceError(http.StatusBadRequest, "invalid placement move request"), nil
	}
	input.TargetNodeID = strings.TrimSpace(input.TargetNodeID)
	input.TargetVolumeID = strings.TrimSpace(input.TargetVolumeID)
	input.StorageHandoffID = strings.TrimSpace(input.StorageHandoffID)
	if input.TargetNodeID == "" || input.TargetVolumeID == "" || input.StorageHandoffID == "" {
		return loadPlacementSourceError(http.StatusBadRequest, "targetNodeId, targetVolumeId, and storageHandoffId are required"), nil
	}
	driver, err := source.server.supervisor.driverFor(load)
	if err != nil || driver.Kind != DriverOCI {
		return loadPlacementSourceError(http.StatusUnprocessableEntity, "load does not have an OCI runtime definition"), nil
	}
	placement, err := control.PlanLoadPlacement(load, driver, LoadPlacementInput{
		PreferredNodeID:  input.TargetNodeID,
		StorageHandoffID: input.StorageHandoffID,
		TargetVolumeID:   input.TargetVolumeID,
	})
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusOK, LoadPlacementMoveResult{
		Placement: placement, StorageHandoffID: input.StorageHandoffID, TargetVolumeID: input.TargetVolumeID,
	})
}

func (source loadPlacementInterfaceSource) DispatchLoad(ctx context.Context, request httpinterface.LoadPlacementMutationRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	var input struct {
		DesiredStatus LoadStatus `json:"desiredStatus"`
		GrantID       string     `json:"grantId,omitempty"`
		ApprovalID    string     `json:"approvalId,omitempty"`
	}
	if err := decodeLoadPlacementBody(request.Body, &input); err != nil {
		return loadPlacementSourceError(http.StatusBadRequest, "invalid dispatch request"), nil
	}
	if input.DesiredStatus != StatusRunning && input.DesiredStatus != StatusStopped {
		return loadPlacementSourceError(http.StatusBadRequest, "desiredStatus must be running or stopped"), nil
	}
	placement, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	approval, authorized, err := control.AuthorizePocketAction(load, placement, remoteLoadAction(input.DesiredStatus), input.GrantID, input.ApprovalID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if !authorized {
		return loadPlacementSourceJSON(http.StatusAccepted, approval)
	}
	record, err := source.server.dispatchRemoteLoadCommand(ctx, control, load.ID, input.DesiredStatus, approval.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return loadPlacementSourceJSON(http.StatusAccepted, record)
}

func (source loadPlacementInterfaceSource) FailoverLoad(ctx context.Context, request httpinterface.LoadPlacementMutationRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	var input struct {
		GrantID    string `json:"grantId,omitempty"`
		ApprovalID string `json:"approvalId,omitempty"`
	}
	if len(request.Body) != 0 {
		if err := decodeLoadPlacementBody(request.Body, &input); err != nil {
			return loadPlacementSourceError(http.StatusBadRequest, "invalid failover request"), nil
		}
	}
	current, err := control.GetLoadPlacement(load.ID)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if err := control.ValidateLoadFailover(current); err != nil {
		return loadPlacementSourceError(http.StatusConflict, err.Error()), nil
	}
	driver, err := source.server.supervisor.driverFor(load)
	if err != nil || driver.Kind != DriverOCI {
		return loadPlacementSourceError(http.StatusUnprocessableEntity, "load does not have an OCI runtime definition"), nil
	}
	replacement, err := control.PlanLoadPlacement(load, driver, LoadPlacementInput{ExcludeNodeID: current.TargetNodeID})
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	control.audit(current.EntityID, "LOAD_FAILOVER_PLANNED", load.ID, map[string]any{
		"previousNodeId": current.TargetNodeID, "targetNodeId": replacement.TargetNodeID, "revision": replacement.Revision,
	})
	state, _ := source.server.store.Get(load.ID)
	result := LoadFailoverResult{Placement: replacement, DesiredStatus: state.DesiredStatus}
	if state.DesiredStatus != StatusRunning {
		return loadPlacementSourceJSON(http.StatusOK, result)
	}
	approval, authorized, err := control.AuthorizePocketAction(load, replacement, "start", input.GrantID, input.ApprovalID)
	if err != nil {
		result.BlockedReason = err.Error()
		control.audit(current.EntityID, "LOAD_FAILOVER_RESTORE_BLOCKED", load.ID, map[string]any{
			"targetNodeId": replacement.TargetNodeID, "revision": replacement.Revision, "reason": result.BlockedReason,
		})
		return loadPlacementSourceJSON(http.StatusAccepted, result)
	}
	if approval.ID != "" {
		result.Approval = &approval
	}
	if !authorized {
		return loadPlacementSourceJSON(http.StatusAccepted, result)
	}
	command, err := source.server.dispatchRemoteLoadCommand(ctx, control, load.ID, StatusRunning, approval.ID)
	if err != nil {
		result.BlockedReason = err.Error()
		control.audit(current.EntityID, "LOAD_FAILOVER_RESTORE_BLOCKED", load.ID, map[string]any{
			"targetNodeId": replacement.TargetNodeID, "revision": replacement.Revision, "reason": result.BlockedReason,
		})
		return loadPlacementSourceJSON(http.StatusAccepted, result)
	}
	result.Command = &command
	control.audit(current.EntityID, "LOAD_FAILOVER_RESTORE_DISPATCHED", load.ID, map[string]any{
		"targetNodeId": replacement.TargetNodeID, "revision": replacement.Revision, "commandId": command.ID,
	})
	return loadPlacementSourceJSON(http.StatusAccepted, result)
}

func (source loadPlacementInterfaceSource) ScaleLoad(ctx context.Context, request httpinterface.LoadPlacementMutationRequest) (httpinterface.InterfaceResponse, error) {
	load, response := source.load(request.ID)
	if response != nil {
		return *response, nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadPlacementSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	var input LoadReplicaScaleInput
	if err := decodeLoadPlacementBody(request.Body, &input); err != nil {
		return loadPlacementSourceError(http.StatusBadRequest, "invalid replica scale request"), nil
	}
	driver, err := source.server.supervisor.driverFor(load)
	if err != nil || driver.Kind != DriverOCI {
		return loadPlacementSourceError(http.StatusUnprocessableEntity, "load does not have an OCI runtime definition"), nil
	}
	value, approval, err := source.server.scaleLoadAcrossHosts(ctx, control, load, driver, input)
	if err != nil {
		return loadPlacementSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if approval != nil {
		return loadPlacementSourceJSON(http.StatusAccepted, map[string]any{"replicaSet": value, "approval": approval})
	}
	return loadPlacementSourceJSON(http.StatusOK, value)
}

func decodeLoadPlacementBody(body []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

var _ httpinterface.LoadPlacementReadSource = loadPlacementInterfaceSource{}

var _ httpinterface.LoadPlacementMutationSource = loadPlacementInterfaceSource{}
