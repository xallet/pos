package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type nodeCollectionInterfaceSource struct{ server *Server }

func (source nodeCollectionInterfaceSource) ListNodes(_ context.Context) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("node source unavailable")
	}
	payload, err := json.Marshal(map[string]any{"nodes": source.server.store.ListNodeTopologies()})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source nodeCollectionInterfaceSource) UpsertNode(_ context.Context, body json.RawMessage) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("node source unavailable")
	}
	var input NodeRecordInput
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&input); err != nil {
		return nodeSourceError(http.StatusBadRequest, "invalid node payload"), nil
	}
	if err := validateNodeInput(input); err != nil {
		return nodeSourceError(http.StatusBadRequest, err.Error()), nil
	}
	if control := source.server.store.ControlPlane(); control != nil {
		if entity, err := control.GetEntity(); err == nil && entity.ID != input.EntityID {
			return nodeSourceError(http.StatusConflict, "node entity does not match authoritative entity"), nil
		}
	}
	node, err := source.server.store.UpsertNode(input)
	if err != nil {
		return nodeSourceError(http.StatusInternalServerError, err.Error()), nil
	}
	payload, err := json.Marshal(node)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func nodeSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.NodeCollectionSource = nodeCollectionInterfaceSource{}
