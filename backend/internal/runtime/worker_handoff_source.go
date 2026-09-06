package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type workerHandoffInterfaceSource struct{ server *Server }

func (source workerHandoffInterfaceSource) AcceptWorkerHandoff(ctx context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	control, ok := source.control()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	var input WorkerHandoffCommandInput
	if err := decodeWorkerHandoffPayload(body, &input); err != nil {
		return workerHandoffSourceError(http.StatusBadRequest, "invalid Worker handoff payload"), nil
	}
	record, duplicate, err := source.server.acceptWorkerHandoffCommand(ctx, control, input)
	if err != nil {
		return workerHandoffSourceError(routingErrorStatus(err), err.Error()), nil
	}
	status := http.StatusAccepted
	if duplicate {
		status = http.StatusOK
	}
	return workerHandoffSourceJSON(status, record)
}

func (source workerHandoffInterfaceSource) ActivateWorkerHandoff(ctx context.Context, handoffID string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	control, ok := source.control()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	var input WorkerHandoffActivationInput
	if err := decodeWorkerHandoffPayload(body, &input); err != nil {
		return workerHandoffSourceError(http.StatusBadRequest, "invalid Worker handoff activation payload"), nil
	}
	if input.HandoffID != handoffID {
		return workerHandoffSourceError(http.StatusBadRequest, "handoffId does not match the activation path"), nil
	}
	record, err := source.server.activateWorkerHandoff(ctx, control, input)
	if err != nil {
		return workerHandoffSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return workerHandoffSourceJSON(http.StatusOK, record)
}

func (source workerHandoffInterfaceSource) CancelWorkerHandoff(ctx context.Context, handoffID string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	control, ok := source.control()
	if !ok {
		return httpinterface.InterfaceResponse{}, errors.New("routing unavailable")
	}
	var input WorkerHandoffCancelInput
	if err := decodeWorkerHandoffPayload(body, &input); err != nil {
		return workerHandoffSourceError(http.StatusBadRequest, "invalid Worker handoff cancellation payload"), nil
	}
	if input.HandoffID != handoffID {
		return workerHandoffSourceError(http.StatusBadRequest, "handoffId does not match the cancellation path"), nil
	}
	record, err := source.server.cancelRemoteWorkerHandoff(ctx, control, input)
	if err != nil {
		return workerHandoffSourceError(routingErrorStatus(err), err.Error()), nil
	}
	return workerHandoffSourceJSON(http.StatusOK, record)
}

func (source workerHandoffInterfaceSource) control() (*ControlPlane, bool) {
	if source.server == nil || source.server.store == nil {
		return nil, false
	}
	return source.server.routing()
}

func decodeWorkerHandoffPayload(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func workerHandoffSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func workerHandoffSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.WorkerHandoffSource = workerHandoffInterfaceSource{}
