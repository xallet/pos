package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type pocketInterfaceSource struct{ server *Server }

func (source pocketInterfaceSource) ListPockets(_ context.Context, serviceID string) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket source unavailable")
	}
	payload, err := json.Marshal(source.server.store.ListPocketViews(serviceID))
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source pocketInterfaceSource) CreatePocket(_ context.Context, request httpinterface.PocketCollectionRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Pocket source unavailable")
	}
	input, err := decodePocketCollectionInput(request)
	if err != nil {
		return pocketSourceError(http.StatusBadRequest, err.Error()), nil
	}
	pocket, err := source.server.store.UpsertPocket(input)
	if err != nil {
		return pocketSourceError(http.StatusBadRequest, err.Error()), nil
	}
	source.server.recordPocketIntent(pocket)
	source.server.supervisor.WakeReconciler()
	view, _ := source.server.pocketViewWithRuntime(pocket.PocketID)
	payload, err := json.Marshal(view)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusCreated}, err
}

func decodePocketCollectionInput(request httpinterface.PocketCollectionRequest) (PocketInput, error) {
	if request.ContentType == "application/yaml" || request.ContentType == "application/x-yaml" || request.ContentType == "text/yaml" {
		return ParsePocketYAML(request.Body)
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	var input PocketInput
	if err := decoder.Decode(&input); err != nil {
		return PocketInput{}, err
	}
	return input, nil
}

func pocketSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": strings.TrimSpace(message)})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.PocketSource = pocketInterfaceSource{}
