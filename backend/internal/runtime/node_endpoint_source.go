package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type nodeEndpointInterfaceSource struct{ server *Server }

var errNodeEndpointNotFound = errors.New("node not found")

func (source nodeEndpointInterfaceSource) ListNodeEndpoints(_ context.Context, nodeID string) (httpinterface.InterfaceResponse, error) {
	control, err := source.authorizedNode(nodeID)
	if err != nil {
		return nodeEndpointControlError(err)
	}
	values, err := control.ListEndpoints(nodeID)
	if err != nil {
		return nodeEndpointSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"endpoints": values})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source nodeEndpointInterfaceSource) CreateNodeEndpoint(_ context.Context, nodeID string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input NodeEndpointInput
	if err := decodeNodeEndpointBody(body, &input); err != nil {
		return nodeEndpointSourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	control, err := source.authorizedNode(nodeID)
	if err != nil {
		return nodeEndpointControlError(err)
	}
	value, err := control.UpsertEndpoint(nodeID, input)
	if err != nil {
		return nodeEndpointSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func (source nodeEndpointInterfaceSource) PatchNodeEndpoint(_ context.Context, nodeID, endpointID string, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	var input NodeEndpointInput
	if err := decodeNodeEndpointBody(body, &input); err != nil {
		return nodeEndpointSourceError(http.StatusBadRequest, "invalid request: "+err.Error()), nil
	}
	input.ID = endpointID
	control, err := source.authorizedNode(nodeID)
	if err != nil {
		return nodeEndpointControlError(err)
	}
	value, err := control.UpsertEndpoint(nodeID, input)
	if err != nil {
		return nodeEndpointSourceError(routingErrorStatus(err), err.Error()), nil
	}
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source nodeEndpointInterfaceSource) authorizedNode(nodeID string) (*ControlPlane, error) {
	if source.server == nil || source.server.store == nil {
		return nil, errors.New("node endpoint source unavailable")
	}
	node, found := source.server.store.GetNode(nodeID)
	if !found {
		return nil, errNodeEndpointNotFound
	}
	control, ok := source.server.routing()
	if !ok {
		return nil, errors.New("routing unavailable")
	}
	entity, err := control.GetEntity()
	if err != nil {
		return nil, err
	}
	if node.EntityID != entity.ID {
		return nil, errNodeEndpointNotFound
	}
	return control, nil
}

func nodeEndpointControlError(err error) (httpinterface.InterfaceResponse, error) {
	if errors.Is(err, errNodeEndpointNotFound) {
		return nodeEndpointSourceError(http.StatusNotFound, err.Error()), nil
	}
	return httpinterface.InterfaceResponse{}, err
}

func decodeNodeEndpointBody(body json.RawMessage, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func nodeEndpointSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.NodeEndpointSource = nodeEndpointInterfaceSource{}
