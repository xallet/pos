package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type hostLoadInterfaceSource struct{ server *Server }

func (source hostLoadInterfaceSource) ListHostLoads(ctx context.Context) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.supervisor == nil {
		return httpinterface.InterfaceResponse{}, errors.New("host load source unavailable")
	}
	now := time.Now().UTC()
	loads := make([]HostLoad, 0, len(hostLoadDefinitions))
	for id := range hostLoadDefinitions {
		load, err := source.server.supervisor.ObserveHostLoad(ctx, id, now)
		if err != nil {
			return httpinterface.InterfaceResponse{}, err
		}
		loads = append(loads, load)
	}
	payload, err := json.Marshal(loads)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

func (source hostLoadInterfaceSource) GetHostLoad(ctx context.Context, request httpinterface.HostLoadRequest) (httpinterface.InterfaceResponse, error) {
	if source.server == nil || source.server.supervisor == nil {
		return httpinterface.InterfaceResponse{}, errors.New("host load source unavailable")
	}
	load, err := source.server.supervisor.ObserveHostLoad(ctx, request.ID, time.Now().UTC())
	if err != nil {
		return httpinterface.InterfaceResponse{Status: http.StatusNotFound, Payload: json.RawMessage(`{"error":"host load not found"}`)}, nil
	}
	payload, err := json.Marshal(load)
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

var _ httpinterface.HostLoadSource = hostLoadInterfaceSource{}
