package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type grantInterfaceSource struct{ server *Server }

func (source grantInterfaceSource) controlPlane() (*ControlPlane, error) {
	return controlPlaneForServer(source.server, "grant")
}

func (source grantInterfaceSource) ListGrants(_ context.Context) (httpinterface.InterfaceResponse, error) {
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	values, err := control.ListGrants()
	if err != nil {
		return policySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"grants": values})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source grantInterfaceSource) CreateGrant(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input GrantInput
	if err := decodePolicyBody(body, &input); err != nil {
		return policySourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.UpsertGrant(input)
	if err != nil {
		return policySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func (source grantInterfaceSource) PatchGrant(_ context.Context, id string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input GrantInput
	if err := decodePolicyBody(body, &input); err != nil {
		return policySourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	input.ID = id
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.UpsertGrant(input)
	if err != nil {
		return policySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

type routeInterfaceSource struct{ server *Server }

func (source routeInterfaceSource) controlPlane() (*ControlPlane, error) {
	return controlPlaneForServer(source.server, "route")
}

func (source routeInterfaceSource) ListRoutes(_ context.Context) (httpinterface.InterfaceResponse, error) {
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	values, err := control.ListRoutes()
	if err != nil {
		return policySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"routes": values})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source routeInterfaceSource) CreateRoute(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input RouteInput
	if err := decodePolicyBody(body, &input); err != nil {
		return policySourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.UpsertRoute(input)
	if err != nil {
		return policySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func (source routeInterfaceSource) PatchRoute(_ context.Context, id string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input RouteInput
	if err := decodePolicyBody(body, &input); err != nil {
		return policySourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	input.ID = id
	control, err := source.controlPlane()
	if err != nil {
		return httpinterface.InterfaceResponse{}, err
	}
	value, err := control.UpsertRoute(input)
	if err != nil {
		return policySourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func decodePolicyBody(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func policySourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.GrantSource = grantInterfaceSource{}
var _ httpinterface.RouteSource = routeInterfaceSource{}
