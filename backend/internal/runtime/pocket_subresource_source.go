package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type pocketSubresourceInterfaceSource struct{ server *Server }

func (source pocketSubresourceInterfaceSource) ListPocketLoads(_ context.Context, request httpinterface.PocketSubresourceRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket source unavailable")
	}
	view, ok := source.server.store.GetPocketView(request.PocketID)
	if !ok {
		return pocketSourceError(http.StatusNotFound, "Pocket not found"), nil
	}
	payload, err := json.Marshal(view.Loads)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source pocketSubresourceInterfaceSource) ListPocketItems(ctx context.Context, request httpinterface.PocketSubresourceRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.pocketController == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket source unavailable")
	}
	items, err := source.server.pocketController.ItemHealthForPocket(ctx, request.PocketID)
	if errors.Is(err, ErrPocketNotFound) {
		return pocketSourceError(http.StatusNotFound, "Pocket not found"), nil
	}
	if err != nil {
		return pocketSourceError(http.StatusInternalServerError, err.Error()), nil
	}
	payload, err := json.Marshal(map[string]any{"pocketId": request.PocketID, "items": items})
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source pocketSubresourceInterfaceSource) GetPocketItem(_ context.Context, request httpinterface.PocketSubresourceRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket source unavailable")
	}
	view, ok := source.server.pocketViewWithRuntime(request.PocketID)
	if !ok {
		return pocketSourceError(http.StatusNotFound, "Pocket not found"), nil
	}
	for _, item := range view.Items {
		if item.ID == request.ItemID {
			payload, err := json.Marshal(map[string]any{"pocketId": request.PocketID, "item": item})
			return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
		}
	}
	return pocketSourceError(http.StatusNotFound, "Pocket Item not found"), nil
}

var _ httpinterface.PocketSubresourceSource = pocketSubresourceInterfaceSource{}
