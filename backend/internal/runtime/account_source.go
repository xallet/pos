package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type accountInterfaceSource struct{ server *Server }

func (source accountInterfaceSource) ListAccountLinks(_ context.Context) (httpinterface.InterfaceResponse, error) {
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	values, err := control.ListAccountLinks()
	if err != nil {
		return accountSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"accountLinks": values})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source accountInterfaceSource) CreateAccountLink(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input AccountLinkInput
	if err := decodeAccountSourceBody(body, &input); err != nil {
		return accountSourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.UpsertAccount(input)
	if err != nil {
		return accountSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func (source accountInterfaceSource) PatchAccountLink(_ context.Context, id string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input AccountLinkInput
	if err := decodeAccountSourceBody(body, &input); err != nil {
		return accountSourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.PatchAccount(id, input)
	if err != nil {
		return accountSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source accountInterfaceSource) ListAccountBindings(_ context.Context, accountID string) (httpinterface.InterfaceResponse, error) {
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	values, err := control.ListAccountBindings(accountID)
	if err != nil {
		return accountSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"bindings": values})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source accountInterfaceSource) CreateAccountBinding(_ context.Context, accountID string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input AccountBindingInput
	if err := decodeAccountSourceBody(body, &input); err != nil {
		return accountSourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.UpsertAccountBinding(accountID, input)
	if err != nil {
		return accountSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func (source accountInterfaceSource) PatchAccountBinding(_ context.Context, accountID, bindingID string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input AccountBindingInput
	if err := decodeAccountSourceBody(body, &input); err != nil {
		return accountSourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	input.ID = bindingID
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.UpsertAccountBinding(accountID, input)
	if err != nil {
		return accountSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source accountInterfaceSource) controlPlane() (*ControlPlane, error) {
	return controlPlaneForServer(source.server, "account")
}

func controlPlaneForServer(server *Server, subject string) (*ControlPlane, error) {
	if server == nil || server.store == nil {
		return nil, errors.New(subject + " source unavailable")
	}
	control, ok := server.routing()
	if !ok {
		return nil, errors.New("routing unavailable")
	}
	return control, nil
}

func decodeAccountSourceBody(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func accountSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.AccountSource = accountInterfaceSource{}
