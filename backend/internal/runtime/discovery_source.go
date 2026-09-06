package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	httpinterface "github.com/akive/xallet/backend/interfaces/http"
)

type discoveryInterfaceSource struct{ server *Server }

func (source discoveryInterfaceSource) Discovery(_ context.Context) (httpinterface.InterfaceResponse, error) {
	if source.server == nil {
		return httpinterface.InterfaceResponse{}, errors.New("discovery source unavailable")
	}
	payload, err := json.Marshal(source.server.discovery())
	return httpinterface.InterfaceResponse{Payload: payload, Status: http.StatusOK}, err
}

var _ httpinterface.DiscoverySource = discoveryInterfaceSource{}
