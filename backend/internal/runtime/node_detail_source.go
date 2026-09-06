package runtime

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type nodeDetailInterfaceSource struct{ server *Server }

func (source nodeDetailInterfaceSource) GetNode(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("node source unavailable")
	}
	node, ok := source.server.store.GetNodeTopology(id)
	if !ok {
		return nodeSourceError(http.StatusNotFound, "node not found"), nil
	}
	detail := NodeTopologyDetail{NodeTopology: node}
	if control, available := source.server.routing(); available {
		entity, err := control.GetEntity()
		if err != nil && !errors.Is(err, ErrControlPlaneNotConfigured) {
			return nodeSourceError(routingErrorStatus(err), err.Error()), nil
		}
		if err == nil && node.EntityID != entity.ID {
			return nodeSourceError(http.StatusNotFound, "node not found"), nil
		}
		if node.NodeKind == NodeKindHost || node.NodeKind == NodeKindGuest {
			inventory, err := control.GetHostRuntimeInventory(node.NodeID)
			if err == nil {
				computer := inventory.Computer
				detail.Computer = &computer
			} else if !errors.Is(err, sql.ErrNoRows) {
				return nodeSourceError(routingErrorStatus(err), err.Error()), nil
			}
		}
	}
	return nodeSourceJSON(http.StatusOK, detail)
}

func (source nodeDetailInterfaceSource) UpsertNode(_ context.Context, request httpinterface.NodeDetailRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("node source unavailable")
	}
	var input NodeRecordInput
	if err := json.NewDecoder(bytes.NewReader(request.Body)).Decode(&input); err != nil {
		return nodeSourceError(http.StatusBadRequest, "invalid node payload"), nil
	}
	input.NodeID = request.ID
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

func nodeSourceJSON(status int, value any) (httpinterface.InterfaceResponse, error) {
	payload, err := json.Marshal(value)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

var _ httpinterface.NodeDetailSource = nodeDetailInterfaceSource{}
