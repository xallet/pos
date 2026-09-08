package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	packageprotocol "github.com/akive/xallet/backend/protocol"
)

type loadHandoffInterfaceSource struct{ server *Server }

func (source loadHandoffInterfaceSource) HandoffLoad(ctx context.Context, request httpinterface.LoadHandoffRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load handoff source unavailable")
	}
	load, ok := source.server.store.GetRuntimeManifest(request.ID)
	if !ok {
		return loadHandoffSourceError(http.StatusNotFound, "Load not found"), nil
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	var input workerHandoffStartInput
	if err := decoder.Decode(&input); err != nil {
		return loadHandoffSourceError(http.StatusBadRequest, "invalid Worker handoff request"), nil
	}
	if input.Mode == "" {
		input.Mode = packageprotocol.WorkerHandoffRestart
	}
	if strings.TrimSpace(input.TargetNodeID) == "" {
		return loadHandoffSourceError(http.StatusBadRequest, "targetNodeId is required"), nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadHandoffSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	record, approval, authorized, err := source.server.dispatchWorkerHandoff(ctx, control, load, input)
	if err != nil {
		return loadHandoffSourceError(routingErrorStatus(err), err.Error()), nil
	}
	if !authorized {
		return loadHandoffSourceJSON(http.StatusAccepted, map[string]any{
			"status":   "requires_approval",
			"approval": approval,
		})
	}
	return loadHandoffSourceJSON(http.StatusAccepted, record)
}

func loadHandoffSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func loadHandoffSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.LoadHandoffSource = loadHandoffInterfaceSource{}
