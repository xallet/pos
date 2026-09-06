package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type loadInterfaceSource struct{ server *Server }

func (source loadInterfaceSource) ListLoads(_ context.Context) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.store == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load source unavailable")
	}
	loads := make([]Load, 0)
	for _, pocket := range source.server.store.ListPocketViews("") {
		loads = append(loads, pocket.Loads...)
	}
	payload, err := json.Marshal(loads)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source loadInterfaceSource) AcceptLoadCommand(ctx context.Context, request httpinterface.LoadCollectionRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil {
		return httpinterface.InterfaceResponse{}, errors.New("Load source unavailable")
	}
	decoder := json.NewDecoder(bytes.NewReader(request.Body))
	decoder.DisallowUnknownFields()
	var input RemoteLoadCommandInput
	if err := decoder.Decode(&input); err != nil {
		return loadSourceError(http.StatusBadRequest, "invalid Load command request"), nil
	}
	control, ok := source.server.routing()
	if !ok {
		return loadSourceError(http.StatusServiceUnavailable, "routing unavailable"), nil
	}
	record, duplicate, err := source.server.acceptRemoteLoadCommand(ctx, control, input)
	if err != nil {
		return loadSourceError(http.StatusBadGateway, err.Error()), nil
	}
	status := http.StatusAccepted
	if duplicate {
		status = http.StatusOK
	}
	payload, err := json.Marshal(record)
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}, err
}

func loadSourceError(status int, message string) httpinterface.InterfaceResponse {
	payload, _ := json.Marshal(map[string]string{"error": message})
	return httpinterface.InterfaceResponse{Payload: payload, Status: status}
}

var _ httpinterface.LoadSource = loadInterfaceSource{}
