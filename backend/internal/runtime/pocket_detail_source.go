package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
	"github.com/google/uuid"
)

type pocketDetailInterfaceSource struct{ server *Server }

func (source pocketDetailInterfaceSource) GetPocket(_ context.Context, id string) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket source unavailable")
	}
	if _, err := uuid.Parse(id); err != nil {
		return pocketSourceError(http.StatusBadRequest, "pocket id must be a UUID"), nil
	}
	view, ok := source.server.pocketViewWithRuntime(id)
	if !ok {
		return pocketSourceError(http.StatusNotFound, "Pocket not found"), nil
	}
	payload, err := json.Marshal(view)
	return httpinterface.InterfaceResponse{
		Payload: payload, Status: http.StatusOK,
		Headers: map[string]string{"Content-Location": "/api/pockets/" + id},
	}, err
}

func (source pocketDetailInterfaceSource) UpdatePocket(_ context.Context, request httpinterface.PocketDetailRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket source unavailable")
	}
	input, err := decodePocketCollectionInput(httpinterface.PocketCollectionRequest{ContentType: request.ContentType, Body: request.Body})
	if err != nil {
		return pocketSourceError(http.StatusBadRequest, err.Error()), nil
	}
	if input.ID != "" && input.ID != request.ID {
		return pocketSourceError(http.StatusBadRequest, "Pocket metadata.id must match the Pocket URL"), nil
	}
	input.ID = request.ID
	pocket, err := source.server.store.UpsertPocket(input)
	if err != nil {
		return pocketSourceError(http.StatusBadRequest, err.Error()), nil
	}
	source.server.recordPocketIntent(pocket)
	source.server.supervisor.WakeReconciler()
	view, _ := source.server.pocketViewWithRuntime(pocket.PocketID)
	payload, err := json.Marshal(view)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

var _ httpinterface.PocketDetailSource = pocketDetailInterfaceSource{}
